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
  var places = null;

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
    title.textContent = courier.dataset.label + " · " + root.dataset.near.replace("{area}", function () {
      return place;
    });
    openLink.href = mapsLink();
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
    var finish = function (message, area) {
      setLocating(false);
      if (mine !== request) {
        return;
      }
      if (area) {
        place = area;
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
            finish(root.dataset.outside, nearestPlace(districts, position.coords.latitude, position.coords.longitude));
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
