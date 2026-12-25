(function () {
  var root = document.querySelector("[data-nearby]");
  if (!root) {
    return;
  }

  var EMBED_URL = "https://www.google.com/maps/embed/v1/search";
  var MAPS_KEPT = 6;
  var ZOOM = "14";
  var DENIED = 1;

  var find = function (name) {
    return root.querySelector("[data-nearby-" + name + "]");
  };
  var stage = find("stage");
  var mapBox = find("map");
  var title = find("title");
  var openLink = find("open");
  var locateButton = find("locate");
  var locateLabel = find("locate-label");
  var error = find("error");
  var form = find("form");
  var areaInput = find("area");
  var buttons = Array.prototype.slice.call(root.querySelectorAll("[data-nearby-courier]"));

  var courier = buttons[0];
  var place = null;
  var maps = [];
  var request = 0;

  function embedUrl() {
    var params = new URLSearchParams();
    params.set("key", root.dataset.key);
    params.set("language", root.dataset.language);
    params.set("q", place.area ? courier.dataset.query + " " + place.area : courier.dataset.query);
    if (place.center) {
      params.set("center", place.center);
      params.set("zoom", ZOOM);
    }
    return EMBED_URL + "?" + params.toString();
  }

  function mapsLink() {
    if (!place || !place.area) {
      return courier.dataset.link;
    }
    var link = new URL(courier.dataset.link);
    link.searchParams.set("query", courier.dataset.query + " " + place.area);
    return link.toString();
  }

  function showError(message) {
    error.textContent = message || "";
    error.hidden = !message;
  }

  function createMap(url) {
    var map = { url: url, loaded: false, frame: document.createElement("iframe") };
    map.frame.className = "nearby-frame";
    map.frame.title = root.dataset.frameTitle;
    map.frame.referrerPolicy = "strict-origin-when-cross-origin";
    map.frame.allowFullscreen = true;
    map.frame.addEventListener("load", function () {
      map.loaded = true;
      update();
    });
    map.frame.src = url;
    stage.appendChild(map.frame);
    return map;
  }

  function currentMap() {
    return maps[maps.length - 1];
  }

  function update() {
    var current = currentMap();
    maps.forEach(function (map) {
      map.frame.classList.toggle("is-current", map === current);
    });
    stage.classList.toggle("is-loading", Boolean(current) && !current.loaded);
  }

  function showMap() {
    var url = embedUrl();
    var kept = maps.filter(function (map) {
      return map.url === url;
    })[0];
    maps = maps.filter(function (map) {
      return map !== kept;
    });
    maps.push(kept || createMap(url));
    while (maps.length > MAPS_KEPT) {
      maps.shift().frame.remove();
    }
    find("empty").hidden = true;
    title.textContent = courier.dataset.label + " · " + (place.area || root.dataset.nearMe);
    openLink.href = mapsLink();
    update();
    mapBox.scrollIntoView({ block: "nearest" });
  }

  function setLocating(on) {
    if (on) {
      locateLabel.dataset.label = locateLabel.textContent;
      locateLabel.textContent = root.dataset.locating;
    } else if (locateLabel.dataset.label) {
      locateLabel.textContent = locateLabel.dataset.label;
    }
    locateButton.disabled = on;
  }

  function locate() {
    if (locateButton.disabled) {
      return;
    }
    showError("");
    if (!navigator.geolocation) {
      showError(root.dataset.failed);
      return;
    }
    var mine = ++request;
    setLocating(true);
    navigator.geolocation.getCurrentPosition(
      function (position) {
        setLocating(false);
        if (mine !== request) {
          return;
        }
        place = { center: position.coords.latitude.toFixed(3) + "," + position.coords.longitude.toFixed(3) };
        showMap();
      },
      function (failure) {
        setLocating(false);
        if (mine === request) {
          showError(failure.code === DENIED ? root.dataset.denied : root.dataset.failed);
        }
      },
      { enableHighAccuracy: false, timeout: 15000, maximumAge: 300000 }
    );
  }

  locateButton.addEventListener("click", locate);

  form.addEventListener("submit", function (event) {
    event.preventDefault();
    var area = areaInput.value.replace(/\s+/g, " ").trim();
    if (!area) {
      areaInput.focus();
      return;
    }
    request += 1;
    showError("");
    place = { area: area };
    areaInput.blur();
    showMap();
  });

  buttons.forEach(function (button) {
    button.addEventListener("click", function () {
      courier = button;
      buttons.forEach(function (other) {
        other.setAttribute("aria-pressed", String(other === button));
      });
      openLink.href = mapsLink();
      if (place) {
        showMap();
      } else {
        locate();
      }
    });
  });
})();
