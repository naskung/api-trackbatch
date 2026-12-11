(function () {
  var box = document.querySelector("[data-ad-frame]");

  function report(state) {
    if (window.parent && window.parent !== window) {
      window.parent.postMessage({ source: "trackbatch-ad", state: state }, window.location.origin);
    }
  }

  if (!box || !box.dataset.adUnit || !box.dataset.gptSrc || !box.dataset.size) {
    report("empty");
    return;
  }

  var parts = box.dataset.size.split("x");
  var size = [parseInt(parts[0], 10), parseInt(parts[1], 10)];
  if (!(size[0] > 0 && size[1] > 0)) {
    report("empty");
    return;
  }

  window.googletag = window.googletag || { cmd: [] };
  var script = document.createElement("script");
  script.src = box.dataset.gptSrc;
  script.async = true;
  script.crossOrigin = "anonymous";
  script.onerror = function () {
    report("empty");
  };
  document.head.appendChild(script);

  window.googletag.cmd.push(function () {
    var googletag = window.googletag;
    var slot = googletag.defineSlot(box.dataset.adUnit, [size], box.id);
    if (!slot) {
      report("empty");
      return;
    }
    slot.addService(googletag.pubads());
    if (box.dataset.npa === "1") {
      googletag.pubads().setPrivacySettings({ nonPersonalizedAds: true });
    }
    googletag.pubads().addEventListener("slotRenderEnded", function (event) {
      if (event.slot === slot) {
        report(event.isEmpty ? "empty" : "filled");
      }
    });
    googletag.enableServices();
    googletag.display(box.id);
  });
})();
