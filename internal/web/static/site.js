(function () {
  var STORAGE_KEY = "trackbatch.lang";
  var COOKIE_NAME = "tb_lang";
  var CONSENT_COOKIE = "tb_consent";
  var SUPPORTED = ["th", "en", "zh-Hans"];

  function readCookie(name) {
    var match = document.cookie.match(new RegExp("(?:^|;\\s*)" + name + "=([^;]+)"));
    return match ? decodeURIComponent(match[1]) : null;
  }

  var accepted = readCookie(CONSENT_COOKIE) === "accepted";

  function readStored() {
    try {
      return window.localStorage.getItem(STORAGE_KEY);
    } catch (error) {
      return null;
    }
  }

  function forgetStored() {
    try {
      window.localStorage.removeItem(STORAGE_KEY);
    } catch (error) {}
  }

  function remember(lang) {
    var cookie = COOKIE_NAME + "=" + encodeURIComponent(lang) + "; path=/; SameSite=Lax";
    if (accepted) {
      try {
        window.localStorage.setItem(STORAGE_KEY, lang);
      } catch (error) {}
      document.cookie = cookie + "; max-age=31536000";
    } else {
      forgetStored();
      document.cookie = cookie;
    }
  }

  var current = document.documentElement.getAttribute("data-lang");
  var saved = readCookie(COOKIE_NAME);
  if (accepted) {
    var stored = readStored();
    if (!saved && stored && SUPPORTED.indexOf(stored) >= 0 && stored !== current) {
      remember(stored);
      window.location.reload();
      return;
    }
    if (current && stored !== current) {
      remember(current);
    }
  } else {
    forgetStored();
    if (saved && SUPPORTED.indexOf(saved) >= 0) {
      remember(saved);
    }
  }

  var select = document.querySelector("[data-lang-select]");
  if (select) {
    select.addEventListener("change", function () {
      remember(select.value);
      window.location.reload();
    });
  }
})();
