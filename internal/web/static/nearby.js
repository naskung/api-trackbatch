(function () {
  var root = document.querySelector("[data-nearby]");
  if (!root) {
    return;
  }

  var EMBED_URL = "https://www.google.com/maps/embed/v1/search";
  var MAPS_KEPT = 6;
  var DENIED = 1;
  var KM_PER_DEGREE = 111.2;
  var FARTHEST_KM = 60;
  var WHOLE_COUNTRY = { latitude: 13.2, longitude: 101, zoom: 6 };
  var STREET_ZOOM = 15;
  var AREA_ZOOM = 13;
  var ROUGH_ZOOM = 11;
  var ROUGH_METRES = 2000;
  var PRESS_ZOOM_STEP = 3;
  var CREDIT = '&copy; <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap contributors</a>';

  var find = function (name) {
    return root.querySelector("[data-nearby-" + name + "]");
  };
  var stage = find("stage");
  var mapBox = find("map");
  var title = find("title");
  var links = find("links");
  var openLink = find("open");
  var againButton = find("again");
  var rough = find("rough");
  var pinButton = find("pin");
  var picker = find("picker");
  var picked = find("picked");
  var pickerPin = find("picker-pin");
  var pinConfirm = find("pin-confirm");
  var pinCancel = find("pin-cancel");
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
  var places = null;
  var leaflet = null;
  var pinMap = null;
  var pinPlace = "";
  var picking = false;
  var spot = null;
  var typed = "";
  var roughKm = 0;

  function searchText() {
    return place ? courier.dataset.query + " near " + place : courier.dataset.query;
  }

  function embedUrl() {
    var params = new URLSearchParams();
    params.set("key", root.dataset.key);
    params.set("language", root.dataset.language);
    params.set("q", searchText());
    return EMBED_URL + "?" + params.toString();
  }

  function mapsLink() {
    var link = new URL(courier.dataset.link);
    link.searchParams.set("query", searchText());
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

  function renderHead() {
    var shown = Boolean(currentMap());
    if (picking) {
      title.textContent = root.dataset.pinHelp;
    } else if (shown) {
      title.textContent = courier.dataset.label + " · " + root.dataset.near.replace("{area}", function () {
        return place;
      });
    } else {
      title.textContent = root.dataset.waiting;
    }
    links.hidden = picking;
    againButton.hidden = !shown;
    rough.hidden = picking || !shown || !roughKm;
    rough.textContent = root.dataset.rough.replace("{km}", roughKm);
  }

  function setPicking(on) {
    picking = on;
    picker.hidden = !on;
    renderHead();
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
    openLink.href = mapsLink();
    setPicking(false);
    update();
    mapBox.scrollIntoView({ block: "nearest" });
  }

  function loadPlaces() {
    if (!places) {
      places = fetch(root.dataset.places).then(function (response) {
        if (!response.ok) {
          throw new Error("places " + response.status);
        }
        return response.json();
      });
      places.catch(function () {
        places = null;
      });
    }
    return places;
  }

  function nearestPlace(districts, latitude, longitude) {
    var narrowing = Math.cos((latitude * Math.PI) / 180);
    var best = { distance: Infinity, area: "" };
    districts.forEach(function (district) {
      for (var i = 1; i < district.length; i += 3) {
        var north = district[i + 1] / 1000 - latitude;
        var east = (district[i + 2] / 1000 - longitude) * narrowing;
        var distance = Math.sqrt(north * north + east * east) * KM_PER_DEGREE;
        if (distance < best.distance) {
          best = { distance: distance, area: district[i] + district[0] };
        }
      }
    });
    return best.distance <= FARTHEST_KM ? best.area : "";
  }

  function middle(points, axis) {
    var total = points.reduce(function (sum, point) {
      return sum + point[axis];
    }, 0);
    return total / points.length / 1000;
  }

  function typedSpot(districts, text) {
    var words = text
      .toLowerCase()
      .split(/[\s,]+/)
      .map(function (word) {
        return word.replace(/^(เขต|แขวง|ตำบล|อำเภอ|จังหวัด|[ตอจ]\.)|ฯ$/g, "");
      })
      .filter(Boolean);
    var matches = function (label) {
      return words.every(function (word) {
        return label.toLowerCase().indexOf(word) >= 0;
      });
    };
    var points = [];
    var collect = function (district, wholeDistrict) {
      for (var i = 1; i < district.length; i += 3) {
        if (wholeDistrict || matches(district[i] + district[0])) {
          points.push([district[i + 1], district[i + 2]]);
        }
      }
      return points.length > 0;
    };
    if (!words.length) {
      return null;
    }
    var named = districts.some(function (district) {
      return matches(district[0]) && collect(district, true);
    });
    if (!named) {
      districts.some(function (district) {
        return collect(district, false);
      });
    }
    return points.length ? { latitude: middle(points, 0), longitude: middle(points, 1), zoom: AREA_ZOOM } : null;
  }

  function loadLeaflet() {
    if (!leaflet) {
      leaflet = new Promise(function (resolve, reject) {
        var waiting = 2;
        var loaded = function () {
          waiting -= 1;
          if (!waiting) {
            resolve(window.L);
          }
        };
        var style = document.createElement("link");
        style.rel = "stylesheet";
        style.href = root.dataset.leafletCss;
        var script = document.createElement("script");
        script.src = root.dataset.leafletJs;
        [style, script].forEach(function (node) {
          node.onload = loaded;
          node.onerror = reject;
          document.head.appendChild(node);
        });
      });
      leaflet.catch(function () {
        leaflet = null;
      });
    }
    return leaflet;
  }

  function readPin(districts) {
    var center = pinMap.getCenter();
    pinPlace = nearestPlace(districts, center.lat, center.lng);
    picked.textContent = pinPlace || root.dataset.pinOutside;
    pinConfirm.disabled = !pinPlace;
  }

  function createPinMap(L, districts) {
    var calm = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    var shown = 0;
    pinMap = L.map(find("picker-map"), {
      attributionControl: false,
      doubleClickZoom: false,
      minZoom: 5,
      zoomAnimation: !calm,
      fadeAnimation: !calm,
      inertia: !calm
    });
    L.control.attribution({ position: "bottomleft", prefix: false }).addTo(pinMap);
    pinMap.on("moveend", function () {
      readPin(districts);
    });
    pinMap.on("click", function (event) {
      var zoom = pinMap.getZoom();
      pinMap.setView(event.latlng, Math.max(zoom, Math.min(zoom + PRESS_ZOOM_STEP, AREA_ZOOM)), { animate: !calm });
    });
    L.tileLayer(root.dataset.tiles, { maxZoom: 19, attribution: CREDIT })
      .on("tileload", function () {
        shown += 1;
      })
      .on("load", function () {
        if (!shown && picking) {
          setTimeout(failPin);
        }
      })
      .addTo(pinMap);
  }

  function failPin() {
    if (pinMap) {
      pinMap.remove();
      pinMap = null;
    }
    setPicking(false);
    showError(root.dataset.pinFailed);
    error.scrollIntoView({ block: "nearest" });
  }

  function openPin() {
    request += 1;
    showError("");
    pickerPin.toggleAttribute("hidden", !pinMap);
    pinConfirm.disabled = true;
    picked.textContent = root.dataset.pinLoading;
    setPicking(true);
    mapBox.scrollIntoView({ block: "nearest" });
    var mine = request;
    Promise.all([loadLeaflet(), loadPlaces()]).then(
      function (ready) {
        if (mine !== request || !picking) {
          return;
        }
        var start = spot || typedSpot(ready[1], typed) || WHOLE_COUNTRY;
        if (!pinMap) {
          createPinMap(ready[0], ready[1]);
        }
        pinMap.invalidateSize({ animate: false });
        pinMap.setView([start.latitude, start.longitude], start.zoom, { animate: false });
        readPin(ready[1]);
        pickerPin.removeAttribute("hidden");
        pinMap.getContainer().focus({ preventScroll: true });
      },
      function () {
        if (mine === request && picking) {
          failPin();
        }
      }
    );
  }

  function closePin() {
    request += 1;
    if (place) {
      showMap();
    } else {
      setPicking(false);
    }
    (place ? againButton : pinButton).focus({ preventScroll: true });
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
    var finish = function (message, area, coords) {
      setLocating(false);
      if (mine !== request) {
        return;
      }
      if (area) {
        var wide = coords.accuracy > ROUGH_METRES;
        place = area;
        spot = { latitude: coords.latitude, longitude: coords.longitude, zoom: wide ? ROUGH_ZOOM : STREET_ZOOM };
        roughKm = wide ? Math.round(coords.accuracy / 1000) : 0;
        showMap();
      } else {
        showError(message);
      }
    };
    setLocating(true);
    navigator.geolocation.getCurrentPosition(
      function (position) {
        loadPlaces().then(
          function (districts) {
            finish(root.dataset.outside, nearestPlace(districts, position.coords.latitude, position.coords.longitude), position.coords);
          },
          function () {
            finish(root.dataset.failed, "");
          }
        );
      },
      function (failure) {
        finish(failure.code === DENIED ? root.dataset.denied : root.dataset.failed, "");
      },
      { enableHighAccuracy: false, timeout: 15000, maximumAge: 0 }
    );
  }

  locateButton.addEventListener("click", locate);
  pinButton.addEventListener("click", openPin);
  againButton.addEventListener("click", openPin);
  pinCancel.addEventListener("click", closePin);
  pinConfirm.addEventListener("click", function () {
    var center = pinMap.getCenter();
    place = pinPlace;
    spot = { latitude: center.lat, longitude: center.lng, zoom: pinMap.getZoom() };
    roughKm = 0;
    closePin();
  });

  form.addEventListener("submit", function (event) {
    event.preventDefault();
    var area = areaInput.value.replace(/\s+/g, " ").trim();
    if (!area) {
      areaInput.focus();
      return;
    }
    request += 1;
    showError("");
    place = area;
    typed = area;
    spot = null;
    roughKm = 0;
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
      if (picking) {
        return;
      }
      if (place) {
        showMap();
      } else {
        locate();
      }
    });
  });
})();
