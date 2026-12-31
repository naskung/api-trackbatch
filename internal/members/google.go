package members

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrSignInCancelled = errors.New("sign-in was cancelled")
	ErrSignInFailed    = errors.New("sign-in failed")
)

const (
	oauthCookie = "tb_oauth"
	oauthPath   = "/account"
	oauthTTL    = 10 * time.Minute
)

func (s *Service) callbackURL() string {
	return s.options.BaseURL + "/account/callback"
}

func (s *Service) SignInURL(w http.ResponseWriter) string {
	state, verifier, nonce := randomToken(), randomToken(), randomToken()
	http.SetCookie(w, &http.Cookie{
		Name: oauthCookie, Value: state + "." + verifier + "." + nonce, Path: oauthPath, MaxAge: int(oauthTTL.Seconds()),
		HttpOnly: true, Secure: s.options.SecureCookies, SameSite: http.SameSiteLaxMode,
	})
	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"response_type":         {"code"},
		"client_id":             {s.options.Google.ClientID},
		"redirect_uri":          {s.callbackURL()},
		"scope":                 {"openid profile"},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
		"prompt":                {"select_account"},
	}
	return s.options.Google.AuthURL + "?" + query.Encode()
}

func (s *Service) CompleteSignIn(w http.ResponseWriter, r *http.Request) error {
	cookie, err := r.Cookie(oauthCookie)
	s.clearCookie(w, oauthCookie, oauthPath)
	query := r.URL.Query()
	if query.Get("error") != "" {
		return ErrSignInCancelled
	}
	if err != nil {
		return fmt.Errorf("%w: missing sign-in cookie", ErrSignInFailed)
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 3 || subtle.ConstantTimeCompare([]byte(parts[0]), []byte(query.Get("state"))) != 1 {
		return fmt.Errorf("%w: state mismatch", ErrSignInFailed)
	}
	code := query.Get("code")
	if code == "" {
		return fmt.Errorf("%w: missing code", ErrSignInFailed)
	}
	who, err := s.exchange(r, code, parts[1], parts[2])
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSignInFailed, err)
	}
	return s.signIn(r.Context(), w, who)
}

func (s *Service) exchange(r *http.Request, code, verifier, nonce string) (identity, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {s.options.Google.ClientID},
		"client_secret": {s.options.Google.ClientSecret},
		"redirect_uri":  {s.callbackURL()},
		"code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, s.options.Google.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return identity{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return identity{}, errors.New("token endpoint unreachable")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil || resp.StatusCode != http.StatusOK {
		return identity{}, fmt.Errorf("token endpoint answered %d", resp.StatusCode)
	}
	var token struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &token); err != nil || token.IDToken == "" {
		return identity{}, errors.New("no id_token in token response")
	}
	return s.identityFrom(token.IDToken, nonce)
}

type idClaims struct {
	Issuer   string          `json:"iss"`
	Audience json.RawMessage `json:"aud"`
	Subject  string          `json:"sub"`
	Expires  int64           `json:"exp"`
	Nonce    string          `json:"nonce"`
	Name     string          `json:"name"`
	Picture  string          `json:"picture"`
}

func (s *Service) identityFrom(idToken, nonce string) (identity, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return identity{}, errors.New("malformed id_token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return identity{}, errors.New("malformed id_token payload")
	}
	var claims idClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return identity{}, errors.New("malformed id_token claims")
	}
	if claims.Issuer != "https://accounts.google.com" && claims.Issuer != "accounts.google.com" {
		return identity{}, errors.New("id_token has the wrong issuer")
	}
	if !audienceIncludes(claims.Audience, s.options.Google.ClientID) {
		return identity{}, errors.New("id_token is for another client")
	}
	if claims.Expires <= s.now().Unix() {
		return identity{}, errors.New("id_token expired")
	}
	if subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(nonce)) != 1 {
		return identity{}, errors.New("id_token nonce mismatch")
	}
	if claims.Subject == "" {
		return identity{}, errors.New("id_token has no subject")
	}
	return identity{Subject: claims.Subject, Name: claims.Name, Picture: claims.Picture}, nil
}

func audienceIncludes(raw json.RawMessage, clientID string) bool {
	var single string
	if json.Unmarshal(raw, &single) == nil {
		return single == clientID
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		for _, aud := range many {
			if aud == clientID {
				return true
			}
		}
	}
	return false
}
