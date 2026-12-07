(function () {
  var STORAGE_KEY = "trackbatch.lang";
  var COOKIE_NAME = "tb_lang";
  var SUPPORTED = ["th", "en", "zh-Hans"];

  function readCookie() {
    var match = document.cookie.match(/(?:^|;\s*)tb_lang=([^;]+)/);
    return match ? decodeURIComponent(match[1]) : null;
  }

  function readStored() {
    try {
      return window.localStorage.getItem(STORAGE_KEY);
    } catch (error) {
      return null;
    }
  }

  function remember(lang) {
    try {
      window.localStorage.setItem(STORAGE_KEY, lang);
    } catch (error) {}
    document.cookie = COOKIE_NAME + "=" + encodeURIComponent(lang) + "; path=/; max-age=31536000; SameSite=Lax";
  }

  var current = document.documentElement.getAttribute("data-lang");
  var stored = readStored();
  if (!readCookie() && stored && SUPPORTED.indexOf(stored) >= 0 && stored !== current) {
    remember(stored);
    window.location.reload();
    return;
  }
  if (current && stored !== current) {
    remember(current);
  }

  var select = document.querySelector("[data-lang-select]");
  if (select) {
    select.addEventListener("change", function () {
      remember(select.value);
      window.location.reload();
    });
  }
})();
