(function () {
  var STORAGE_KEY = "trackbatch.lang";
  var COOKIE_NAME = "tb_lang";
  var CONSENT_COOKIE = "tb_consent";
  var CLOSED_COOKIE = "tb_ads_closed";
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

  var menu = document.querySelector("[data-lang-menu]");
  if (menu) {
    menu.addEventListener("click", function (event) {
      var option = event.target.closest("[data-lang-option]");
      if (!option) {
        return;
      }
      event.preventDefault();
      menu.open = false;
      var lang = option.getAttribute("data-lang-option");
      if (lang === current) {
        return;
      }
      remember(lang);
      window.location.reload();
    });
    document.addEventListener("click", function (event) {
      if (menu.open && !menu.contains(event.target)) {
        menu.open = false;
      }
    });
    document.addEventListener("keydown", function (event) {
      if (event.key === "Escape" && menu.open) {
        menu.open = false;
        menu.querySelector("summary").focus();
      }
    });
  }

  var accountMenu = document.querySelector("[data-account-menu]");
  if (accountMenu) {
    accountMenu.addEventListener("toggle", function () {
      if (accountMenu.open && menu) {
        menu.open = false;
      }
    });
    if (menu) {
      menu.addEventListener("toggle", function () {
        if (menu.open) {
          accountMenu.open = false;
        }
      });
    }
    document.addEventListener("click", function (event) {
      if (accountMenu.open && !accountMenu.contains(event.target)) {
        accountMenu.open = false;
      }
    });
    document.addEventListener("keydown", function (event) {
      if (event.key === "Escape" && accountMenu.open) {
        accountMenu.open = false;
        accountMenu.querySelector("summary").focus();
      }
    });
    accountMenu.querySelectorAll(".account-menu-links a").forEach(function (link) {
      link.addEventListener("click", function () {
        accountMenu.open = false;
      });
    });
  }

  var usageChart = document.querySelector("[data-usage-chart]");
  if (usageChart) {
    var readout = document.querySelector("[data-usage-readout]");
    var activeDay = null;
    var showDay = function (day) {
      if (activeDay) {
        activeDay.classList.remove("is-active");
      }
      activeDay = day;
      if (day) {
        day.classList.add("is-active");
      }
      if (readout) {
        readout.textContent = day ? day.querySelector("title").textContent : readout.dataset.hint || "";
        readout.classList.toggle("is-live", Boolean(day));
      }
    };
    usageChart.addEventListener("pointerover", function (event) {
      var day = event.target.closest("[data-usage-day]");
      if (day) {
        showDay(day);
      }
    });
    usageChart.addEventListener("pointerleave", function () {
      showDay(null);
    });
  }

  var groupDigits = function (n) {
    return String(n).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
  };

  var customQuote = function (input) {
    var tiers = (input.dataset.tiers || "")
      .split(",")
      .map(function (part) {
        var pair = part.split(":");
        return { credits: parseInt(pair[0], 10), price: parseInt(pair[1], 10) };
      })
      .filter(function (tier) {
        return tier.credits > 0 && tier.price > 0;
      });
    var n = Number(input.value);
    if (!tiers.length || !Number.isInteger(n) || n < Number(input.min) || n > Number(input.max)) {
      return null;
    }
    var tier = tiers[0];
    tiers.forEach(function (t) {
      if (t.credits <= n) {
        tier = t;
      }
    });
    var price = Math.floor((n * tier.price + tier.credits - 1) / tier.credits);
    tiers.forEach(function (t) {
      if (t.credits >= n && t.price < price) {
        price = t.price;
      }
    });
    return { credits: groupDigits(n), price: groupDigits(price), per: (price / n).toFixed(2) };
  };

  document.querySelectorAll("[data-custom-input]").forEach(function (input) {
    var output = input.form && input.form.querySelector("[data-custom-price]");
    if (!output || !input.dataset.tiers) {
      return;
    }
    input.addEventListener("input", function () {
      var quote = customQuote(input);
      output.textContent = quote
        ? output.dataset.template.replace("{price}", quote.price).replace("{per}", quote.per)
        : output.dataset.range;
    });
  });

  var buyDialog = document.querySelector("[data-buy-dialog]");
  if (buyDialog && typeof buyDialog.showModal === "function") {
    var buyForm = null;
    var goButton = buyDialog.querySelector("[data-buy-go]");
    var goLabel = buyDialog.querySelector("[data-buy-go-label]");
    var goIdle = goLabel.textContent;
    var cancelButtons = buyDialog.querySelectorAll("[data-buy-cancel]");
    var setBusy = function (busy) {
      goButton.disabled = busy;
      goLabel.textContent = busy ? goButton.dataset.busy : goIdle;
      cancelButtons.forEach(function (button) {
        button.disabled = busy;
      });
    };
    var put = function (name, value) {
      buyDialog.querySelector("[data-buy-" + name + "]").textContent = buyDialog.dataset[name].replace("{n}", value);
    };
    document.querySelectorAll("form[data-buy-confirm]").forEach(function (form) {
      form.addEventListener("submit", function (event) {
        var custom = form.querySelector("[data-custom-input]");
        var quote = custom ? customQuote(custom) : { credits: form.dataset.credits, price: form.dataset.price, per: form.dataset.per };
        if (!quote) {
          return;
        }
        event.preventDefault();
        buyForm = form;
        put("credits", quote.credits);
        put("price", quote.price);
        put("per", quote.per);
        setBusy(false);
        buyDialog.showModal();
      });
    });
    goButton.addEventListener("click", function () {
      if (buyForm) {
        setBusy(true);
        buyForm.submit();
      }
    });
    cancelButtons.forEach(function (button) {
      button.addEventListener("click", function () {
        buyDialog.close();
      });
    });
    buyDialog.addEventListener("click", function (event) {
      if (event.target === buyDialog && !goButton.disabled) {
        buyDialog.close();
      }
    });
    buyDialog.addEventListener("cancel", function (event) {
      if (goButton.disabled) {
        event.preventDefault();
      }
    });
    window.addEventListener("pageshow", function (event) {
      if (event.persisted) {
        setBusy(false);
        if (buyDialog.open) {
          buyDialog.close();
        }
      }
    });
  }

  if (navigator.clipboard) {
    document.querySelectorAll("[data-copy]").forEach(function (button) {
      var label = button.querySelector("[data-copy-label]");
      var idle = label ? label.textContent : "";
      var timer = 0;
      button.hidden = false;
      button.addEventListener("click", function () {
        navigator.clipboard
          .writeText(button.dataset.copy)
          .then(function () {
            if (label) {
              label.textContent = button.dataset.copied || idle;
            }
            button.classList.add("is-done");
            window.clearTimeout(timer);
            timer = window.setTimeout(function () {
              if (label) {
                label.textContent = idle;
              }
              button.classList.remove("is-done");
            }, 2000);
          })
          .catch(function () {});
      });
    });
  }

  var presence = document.querySelector("[data-presence]");
  if (presence && window.fetch) {
    var numbers = new Intl.NumberFormat(document.documentElement.lang || undefined);
    var show = function (name, value) {
      var target = presence.querySelector("[data-presence-" + name + "]");
      if (target && typeof value === "number") {
        target.textContent = target.getAttribute("data-template").replace("{n}", numbers.format(value));
      }
    };
    var ping = function () {
      if (document.visibilityState === "hidden") {
        return;
      }
      window
        .fetch("/api/presence", { method: "POST", credentials: "same-origin", cache: "no-store" })
        .then(function (response) {
          return response.ok ? response.json() : null;
        })
        .then(function (stats) {
          if (stats) {
            show("online", stats.online);
            show("visitors", stats.visitors);
          }
        })
        .catch(function () {});
    };
    ping();
    window.setInterval(ping, 60000);
    document.addEventListener("visibilitychange", function () {
      if (document.visibilityState === "visible") {
        ping();
      }
    });
  }

  document.addEventListener("click", function (event) {
    var button = event.target.closest("[data-dismiss]");
    if (!button) {
      return;
    }
    var box = button.closest("[data-dismissible]");
    if (!box) {
      return;
    }
    box.hidden = true;
    var kind = box.getAttribute("data-dismissible");
    if (kind) {
      var closed = (readCookie(CLOSED_COOKIE) || "").split(".").filter(function (part) {
        return part && part !== kind;
      });
      closed.push(kind);
      document.cookie = CLOSED_COOKIE + "=" + closed.join(".") + "; path=/; SameSite=Lax";
    }
  });

  var still = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  document.querySelectorAll("[data-ad-zone]").forEach(function (zone) {
    var slides = zone.querySelectorAll("[data-ad-slide]");
    var dots = zone.querySelectorAll("[data-ad-dot]");
    if (slides.length < 2) {
      return;
    }
    var current = 0;
    slides.forEach(function (slide, index) {
      if (!slide.hidden) {
        current = index;
      }
    });
    var show = function (index) {
      current = (index + slides.length) % slides.length;
      slides.forEach(function (slide, i) {
        slide.hidden = i !== current;
      });
      dots.forEach(function (dot, i) {
        if (i === current) {
          dot.setAttribute("aria-current", "true");
        } else {
          dot.removeAttribute("aria-current");
        }
      });
    };
    dots.forEach(function (dot, index) {
      dot.addEventListener("click", function () {
        show(index);
      });
    });
    if (still) {
      return;
    }
    var paused = false;
    zone.addEventListener("pointerenter", function () {
      paused = true;
    });
    zone.addEventListener("pointerleave", function () {
      paused = false;
    });
    zone.addEventListener("focusin", function () {
      paused = true;
    });
    zone.addEventListener("focusout", function () {
      paused = false;
    });
    window.setInterval(function () {
      if (!paused && !document.hidden && !zone.hidden) {
        show(current + 1);
      }
    }, 7000);
  });

  var dock = document.querySelector("[data-dock]");
  var bar = document.querySelector("[data-consent-bar]");
  if (dock && bar) {
    var lift = function () {
      dock.style.bottom = bar.isConnected && !bar.hidden ? bar.offsetHeight + 12 + "px" : "";
    };
    lift();
    window.addEventListener("resize", lift);
  }

  var panel = document.querySelector("[data-chat-panel]");
  var launcher = document.querySelector("[data-chat-launcher]");
  if (panel && launcher && window.fetch) {
    setupChat(panel, launcher);
  }

  function setupChat(panel, launcher) {
    var log = panel.querySelector("[data-chat-log]");
    var body = panel.querySelector(".chat-body");
    var form = panel.querySelector("[data-chat-form]");
    var input = form.querySelector("textarea");
    var error = panel.querySelector("[data-chat-error]");
    var dot = launcher.querySelector("[data-chat-dot]");
    var lastId = 0;
    var active = launcher.getAttribute("data-chat-active") === "1";
    var timer = null;
    var times = new Intl.DateTimeFormat(document.documentElement.lang || undefined, { hour: "2-digit", minute: "2-digit" });

    launcher.hidden = false;

    function isOpen() {
      return !panel.hidden;
    }

    function showError(key) {
      if (!key) {
        error.hidden = true;
        error.textContent = "";
        return;
      }
      error.textContent = panel.getAttribute("data-error-" + key) || panel.getAttribute("data-error-send");
      error.hidden = false;
    }

    function append(messages) {
      var fromTeam = false;
      messages.forEach(function (message) {
        if (message.id <= lastId) {
          return;
        }
        lastId = message.id;
        var item = document.createElement("li");
        var visitor = message.from === "visitor";
        item.className = visitor ? "from-visitor" : "from-team";
        var meta = document.createElement("span");
        meta.className = "chat-meta";
        meta.textContent = panel.getAttribute(visitor ? "data-you" : "data-team") + " · " + times.format(new Date(message.at));
        item.appendChild(meta);
        item.appendChild(document.createTextNode(message.body));
        log.appendChild(item);
        if (!visitor) {
          fromTeam = true;
        }
      });
      if (messages.length) {
        body.scrollTop = body.scrollHeight;
      }
      return fromTeam;
    }

    function poll(first) {
      if (document.visibilityState === "hidden" || (!active && !first)) {
        return;
      }
      window
        .fetch("/chat/messages?after=" + lastId, { credentials: "same-origin", cache: "no-store" })
        .then(function (response) {
          return response.ok ? response.json() : null;
        })
        .then(function (data) {
          if (!data) {
            return;
          }
          active = active || data.active;
          var fromTeam = append(data.messages || []);
          if (fromTeam && !first && !isOpen()) {
            dot.hidden = false;
          }
        })
        .catch(function () {});
    }

    function schedule() {
      if (timer) {
        window.clearInterval(timer);
      }
      timer = window.setInterval(poll, isOpen() ? 5000 : 30000);
    }

    function open() {
      panel.hidden = false;
      launcher.hidden = true;
      dot.hidden = true;
      if (dock) {
        dock.classList.add("chat-open");
      }
      poll(true);
      schedule();
      input.focus();
    }

    function close() {
      panel.hidden = true;
      launcher.hidden = false;
      if (dock) {
        dock.classList.remove("chat-open");
      }
      schedule();
    }

    document.addEventListener("click", function (event) {
      if (event.target.closest("[data-chat-open]")) {
        open();
      } else if (event.target.closest("[data-chat-close]")) {
        close();
      }
    });

    input.addEventListener("keydown", function (event) {
      if (event.key === "Enter" && !event.shiftKey && !event.isComposing) {
        event.preventDefault();
        form.requestSubmit();
      }
    });

    form.addEventListener("submit", function (event) {
      event.preventDefault();
      var text = input.value.trim();
      if (!text) {
        return;
      }
      showError(null);
      var button = form.querySelector("button");
      button.disabled = true;
      window
        .fetch("/chat/messages", {
          method: "POST",
          credentials: "same-origin",
          cache: "no-store",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ body: text }),
        })
        .then(function (response) {
          return response.json().then(function (data) {
            return { ok: response.ok, data: data };
          });
        })
        .then(function (result) {
          if (!result.ok) {
            var code = result.data && result.data.error;
            showError(code === "rate_limited" ? "limit" : code === "too_long" ? "long" : code === "closed" ? "closed" : "send");
            return;
          }
          active = true;
          input.value = "";
          append([result.data.message]);
        })
        .catch(function () {
          showError("send");
        })
        .then(function () {
          button.disabled = false;
        });
    });

    if (active) {
      poll(true);
    }
    schedule();
    document.addEventListener("visibilitychange", function () {
      if (document.visibilityState === "visible") {
        poll(false);
      }
    });
  }

  var story = document.querySelector("[data-story]");
  if (story && "IntersectionObserver" in window) {
    story.classList.add("story-wait");
    var storyWatcher = new IntersectionObserver(function (entries) {
      var seen = entries.some(function (entry) {
        var room = entry.rootBounds ? entry.rootBounds.height : window.innerHeight;
        return entry.intersectionRatio >= 0.6 || entry.intersectionRect.height >= room * 0.5;
      });
      if (seen) {
        story.classList.remove("story-wait");
        storyWatcher.disconnect();
      }
    }, { threshold: [0, 0.2, 0.3, 0.4, 0.5, 0.6, 0.8, 1] });
    storyWatcher.observe(story);
  }
})();
