package members

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/naskung/api-trackbatch/internal/storage"
)

const (
	maxNameLength  = 60
	maxPictureSize = 256 * 1024
	pictureTimeout = 4 * time.Second
	pictureHosts   = ".googleusercontent.com"
)

var pictureTypes = []string{"image/jpeg", "image/png", "image/webp", "image/gif"}

type identity struct {
	Subject string
	Name    string
	Picture string
}

func cleanName(raw string) string {
	visible := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == unicode.ReplacementChar || !unicode.IsPrint(r):
			return -1
		}
		return r
	}, strings.ToValidUTF8(raw, ""))
	name := []rune(strings.Join(strings.Fields(visible), " "))
	if len(name) > maxNameLength {
		name = name[:maxNameLength]
	}
	return strings.TrimSpace(string(name))
}

func (s *Service) allowedPicture(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Host == "" {
		return false
	}
	if origin := s.options.Google.PictureOrigin; origin != "" {
		return u.Scheme+"://"+u.Host == origin
	}
	return u.Scheme == "https" && strings.HasSuffix(u.Host, pictureHosts)
}

func (s *Service) fetchPicture(ctx context.Context, raw string) (string, []byte, error) {
	if !s.allowedPicture(raw) {
		return "", nil, errors.New("picture is not on a Google host")
	}
	ctx, cancel := context.WithTimeout(ctx, pictureTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", nil, errors.New("picture address is not valid")
	}
	client := *s.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, errors.New("picture host unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("picture host answered %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPictureSize+1))
	if err != nil {
		return "", nil, errors.New("picture could not be read")
	}
	if len(data) > maxPictureSize {
		return "", nil, errors.New("picture is too large")
	}
	kind := http.DetectContentType(data)
	if !slices.Contains(pictureTypes, kind) {
		return "", nil, errors.New("picture is not an image")
	}
	return kind, data, nil
}

func (s *Service) profileOf(ctx context.Context, who identity) storage.SessionProfile {
	profile := storage.SessionProfile{Name: cleanName(who.Name)}
	if who.Picture == "" {
		return profile
	}
	kind, data, err := s.fetchPicture(ctx, who.Picture)
	if err != nil {
		s.logger.Warn("member picture skipped", "error", err)
		return profile
	}
	sum := sha256.Sum256(data)
	profile.PictureKey, profile.PictureType, profile.Picture = hex.EncodeToString(sum[:8]), kind, data
	return profile
}

func (s *Service) Picture(r *http.Request) (storage.SessionProfile, bool) {
	if !s.Enabled() {
		return storage.SessionProfile{}, false
	}
	cookie, err := r.Cookie(SessionCookie)
	if err != nil || cookie.Value == "" {
		return storage.SessionProfile{}, false
	}
	profile, ok, err := s.store.SessionPicture(r.Context(), hashToken(cookie.Value), s.now())
	if err != nil {
		s.logger.Error("read member picture failed", "error", err)
		return storage.SessionProfile{}, false
	}
	return profile, ok
}
