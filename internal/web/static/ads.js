(function () {
  var container = document.querySelector("[data-ad-slot]");
  if (!container) {
    return;
  }
  var frame = container.querySelector(".ad-frame");
  if (!frame || !container.dataset.adUnit || !container.dataset.gptSrc) {
    container.hidden = true;
    return;
  }

  function parseSize(text) {
    var parts = String(text || "").split("x");
    return [parseInt(parts[0], 10), parseInt(parts[1], 10)];
  }

  var desktop = parseSize(container.dataset.desktopSize);
  var mobile = parseSize(container.dataset.mobileSize);

  window.googletag = window.googletag || { cmd: [] };
  var script = document.createElement("script");
  script.src = container.dataset.gptSrc;
  script.async = true;
  script.crossOrigin = "anonymous";
  script.onerror = function () {
    container.hidden = true;
  };
  document.head.appendChild(script);

  window.googletag.cmd.push(function () {
    var googletag = window.googletag;
    var mapping = googletag.sizeMapping()
      .addSize([768, 0], [desktop])
      .addSize([0, 0], [mobile])
      .build();
    var slot = googletag.defineSlot(container.dataset.adUnit, [desktop, mobile], frame.id);
    if (!slot) {
      container.hidden = true;
      return;
    }
    slot.defineSizeMapping(mapping).addService(googletag.pubads());
    if (container.dataset.npa === "1") {
      googletag.pubads().setPrivacySettings({ nonPersonalizedAds: true });
    }
    googletag.pubads().collapseEmptyDivs(true);
    googletag.pubads().enableLazyLoad({ fetchMarginPercent: 100, renderMarginPercent: 50 });
    googletag.pubads().addEventListener("slotRenderEnded", function (event) {
      if (event.slot === slot && event.isEmpty) {
        container.hidden = true;
      }
    });
    googletag.enableServices();
    googletag.display(frame.id);
  });
})();
