(function () {
  var holders = Array.prototype.slice.call(document.querySelectorAll("[data-adsense-src]"));
  if (!holders.length) {
    return;
  }

  function hide(holder) {
    var zone = holder.closest("[data-ad-zone]");
    (zone || holder).hidden = true;
  }

  window.adsbygoogle = window.adsbygoogle || [];
  if (holders[0].dataset.npa === "1") {
    window.adsbygoogle.requestNonPersonalizedAds = 1;
  }

  var script = document.createElement("script");
  script.src = holders[0].dataset.adsenseSrc;
  script.async = true;
  script.crossOrigin = "anonymous";
  script.onerror = function () {
    holders.forEach(hide);
  };
  document.head.appendChild(script);

  holders.forEach(function (holder) {
    var ins = holder.querySelector("ins.adsbygoogle");
    if (!ins) {
      hide(holder);
      return;
    }
    if (window.MutationObserver) {
      new MutationObserver(function () {
        if (ins.getAttribute("data-ad-status") === "unfilled") {
          hide(holder);
        }
      }).observe(ins, { attributes: true, attributeFilter: ["data-ad-status"] });
    }
    try {
      window.adsbygoogle.push({});
    } catch (error) {
      hide(holder);
    }
  });
})();
