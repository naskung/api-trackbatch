(function () {
  "use strict";

  var make = function (tag, className, text) {
    var node = document.createElement(tag);
    if (className) {
      node.className = className;
    }
    if (text !== undefined) {
      node.textContent = text;
    }
    return node;
  };

  var getJSON = function (url) {
    return fetch(url, { credentials: "same-origin", headers: { Accept: "application/json" } }).then(function (response) {
      if (!response.ok) {
        throw new Error(String(response.status));
      }
      return response.json();
    });
  };

  var visible = function () {
    return document.visibilityState === "visible";
  };

  var submitOnEnter = function (area, submit) {
    area.addEventListener("keydown", function (event) {
      if (event.key === "Enter" && !event.shiftKey && !event.isComposing) {
        event.preventDefault();
        if (area.value.trim() !== "") {
          submit();
        }
      }
    });
  };

  var addMessage = function (log, message, visitor) {
    var item = make("li", "msg msg-" + (message.from === "admin" ? "admin" : "visitor"));
    item.appendChild(make("span", "msg-meta", (message.from === "admin" ? message.admin || "" : visitor) + " · " + message.at));
    item.appendChild(document.createTextNode(message.body));
    log.appendChild(item);
  };

  document.querySelectorAll("[data-auto-submit]").forEach(function (el) {
    el.addEventListener("change", function () {
      el.form.submit();
    });
  });

  document.querySelectorAll("[data-print]").forEach(function (button) {
    button.hidden = false;
    button.addEventListener("click", function () {
      window.print();
    });
  });

  document.querySelectorAll("form[data-confirm]").forEach(function (form) {
    form.addEventListener("submit", function (event) {
      if (!window.confirm(form.getAttribute("data-confirm"))) {
        event.preventDefault();
      }
    });
  });

  document.querySelectorAll("[data-package-select]").forEach(function (select) {
    var form = select.form;
    var sync = function () {
      var custom = select.value === "custom";
      form.querySelectorAll("[data-custom]").forEach(function (field) {
        field.hidden = !custom;
        var input = field.querySelector("input");
        if (input) {
          input.disabled = !custom;
          if (input.name === "credits") {
            input.required = custom;
          }
        }
      });
    };
    select.addEventListener("change", sync);
    sync();
  });

  document.querySelectorAll("textarea[data-submit-on-enter]").forEach(function (area) {
    submitOnEnter(area, function () {
      area.form.requestSubmit();
    });
  });

  document.querySelectorAll("[data-chart]").forEach(function (chart) {
    var readout = chart.querySelector("[data-chart-readout]");
    if (!readout) {
      return;
    }
    var active = null;
    var clear = function () {
      if (active) {
        active.classList.remove("is-active");
        active = null;
      }
      readout.textContent = readout.getAttribute("data-hint") || "";
      readout.classList.remove("is-live");
    };
    var show = function (point) {
      if (point === active) {
        return;
      }
      clear();
      var title = point.querySelector("title");
      if (!title) {
        return;
      }
      active = point;
      point.classList.add("is-active");
      readout.textContent = title.textContent;
      readout.classList.add("is-live");
    };
    chart.querySelectorAll("svg[role=img]").forEach(function (svg) {
      svg.addEventListener("pointerover", function (event) {
        var point = event.target.closest("[data-point]");
        if (point) {
          show(point);
        }
      });
      svg.addEventListener("pointerleave", clear);
    });
  });

  var dock = document.querySelector("[data-admin-chat]");
  var dockBusy = function () {
    if (!dock) {
      return false;
    }
    var panel = dock.querySelector("[data-chat-panel]");
    return !panel.hidden;
  };

  var refresh = document.querySelector("[data-refresh]");
  if (refresh) {
    var seconds = parseInt(refresh.getAttribute("data-refresh"), 10) || 30;
    window.setInterval(function () {
      if (visible() && !dockBusy()) {
        window.location.reload();
      }
    }, seconds * 1000);
  }

  var log = document.querySelector("[data-thread-log]");
  if (log) {
    var last = parseInt(log.getAttribute("data-last"), 10) || 0;
    var url = log.getAttribute("data-poll");
    var visitor = log.getAttribute("data-visitor");
    var busy = false;
    var scrollDown = function () {
      log.scrollTop = log.scrollHeight;
    };
    var poll = function () {
      if (busy || !visible()) {
        return;
      }
      busy = true;
      getJSON(url + "?after=" + last)
        .then(function (data) {
          var messages = data.messages || [];
          messages.forEach(function (message) {
            if (message.id > last) {
              addMessage(log, message, visitor);
              last = message.id;
            }
          });
          if (messages.length) {
            scrollDown();
          }
        })
        .catch(function () {})
        .then(function () {
          busy = false;
        });
    };
    scrollDown();
    window.setInterval(poll, 5000);
    document.addEventListener("visibilitychange", poll);
    var reply = document.getElementById("reply");
    if (reply) {
      reply.focus();
    }
  }

  if (dock) {
    var base = dock.getAttribute("data-base");
    var inboxUrl = dock.getAttribute("data-inbox");
    var panel = dock.querySelector("[data-chat-panel]");
    var launcher = dock.querySelector("[data-chat-launcher]");
    var badge = dock.querySelector("[data-chat-badge]");
    var list = dock.querySelector("[data-chat-list]");
    var convo = dock.querySelector("[data-chat-convo]");
    var chatLog = dock.querySelector("[data-chat-log]");
    var form = dock.querySelector("[data-chat-form]");
    var input = form.querySelector("textarea");
    var send = form.querySelector("button");
    var error = dock.querySelector("[data-chat-error]");
    var back = dock.querySelector("[data-chat-back]");
    var title = dock.querySelector("[data-chat-title]");
    var full = dock.querySelector("[data-chat-full]");
    var icon = launcher.querySelector("svg");
    var state = { open: false, thread: 0, last: 0, busy: false };

    var setBadge = function (unread) {
      badge.hidden = !unread;
      badge.textContent = unread > 99 ? "99+" : String(unread);
      var nav = document.querySelector("[data-unread]");
      if (nav) {
        nav.textContent = String(unread);
        nav.hidden = !unread;
      }
      var tile = document.querySelector("[data-kpi=chat]");
      if (tile) {
        tile.querySelector("strong").textContent = String(unread);
        tile.classList.toggle("needs-action", unread > 0);
      }
    };

    var renderList = function (threads) {
      list.textContent = "";
      if (!threads.length) {
        list.appendChild(make("p", "chat-empty", dock.getAttribute("data-empty")));
        return;
      }
      threads.forEach(function (thread) {
        var button = make("button", "chat-thread" + (thread.unread ? " unread" : ""));
        button.type = "button";
        button.setAttribute("data-thread", String(thread.id));
        var avatar = make("span", "avatar avatar-sm");
        avatar.appendChild(icon.cloneNode(true));
        var main = make("span", "thread-main");
        main.appendChild(make("span", "thread-who", thread.who));
        main.appendChild(make("span", "thread-last", (thread.mine ? dock.getAttribute("data-mine") + " " : "") + thread.last));
        var side = make("span", "thread-side");
        side.appendChild(make("span", "thread-time", thread.at));
        if (thread.unread) {
          side.appendChild(make("span", "badge", String(thread.unread)));
        }
        button.appendChild(avatar);
        button.appendChild(main);
        button.appendChild(side);
        button.addEventListener("click", function () {
          openThread(thread.id, thread.who);
        });
        list.appendChild(button);
      });
    };

    var refreshInbox = function () {
      if (!visible()) {
        return;
      }
      getJSON(inboxUrl)
        .then(function (data) {
          setBadge(data.unread || 0);
          if (state.open && !state.thread) {
            renderList(data.threads || []);
          }
        })
        .catch(function () {});
    };

    var pollThread = function () {
      if (!state.thread) {
        return;
      }
      if (state.busy) {
        window.setTimeout(pollThread, 400);
        return;
      }
      state.busy = true;
      var id = state.thread;
      getJSON(base + "/chat/" + id + "/messages?after=" + state.last)
        .then(function (data) {
          if (id !== state.thread) {
            return;
          }
          var messages = data.messages || [];
          messages.forEach(function (message) {
            if (message.id > state.last) {
              addMessage(chatLog, message, dock.getAttribute("data-visitor"));
              state.last = message.id;
            }
          });
          if (messages.length) {
            chatLog.scrollTop = chatLog.scrollHeight;
            refreshInbox();
          }
        })
        .catch(function () {})
        .then(function () {
          state.busy = false;
        });
    };

    var openThread = function (id, who) {
      state.thread = id;
      state.last = 0;
      chatLog.textContent = "";
      title.textContent = who;
      full.href = base + "/chat/" + id;
      list.hidden = true;
      convo.hidden = false;
      back.hidden = false;
      error.hidden = true;
      pollThread();
      input.focus();
    };

    var showList = function () {
      state.thread = 0;
      title.textContent = dock.getAttribute("data-title");
      full.href = base + "/chat";
      convo.hidden = true;
      list.hidden = false;
      back.hidden = true;
      list.textContent = "";
      list.appendChild(make("p", "chat-empty", dock.getAttribute("data-loading")));
      refreshInbox();
    };

    var setOpen = function (open) {
      state.open = open;
      panel.hidden = !open;
      launcher.hidden = open;
      launcher.setAttribute("aria-expanded", String(open));
      if (open) {
        showList();
        dock.querySelector("[data-chat-close]").focus();
      } else {
        state.thread = 0;
        launcher.focus();
      }
    };

    var reply = function () {
      var body = input.value.trim();
      if (!body || !state.thread || send.disabled) {
        return;
      }
      send.disabled = true;
      error.hidden = true;
      fetch(base + "/chat/" + state.thread + "/reply", {
        method: "POST",
        credentials: "same-origin",
        headers: { Accept: "application/json", "Content-Type": "application/x-www-form-urlencoded" },
        body: new URLSearchParams({ body: input.value }).toString(),
      })
        .then(function (response) {
          if (!response.ok) {
            throw new Error(String(response.status));
          }
          input.value = "";
          pollThread();
        })
        .catch(function () {
          error.textContent = dock.getAttribute("data-error");
          error.hidden = false;
        })
        .then(function () {
          send.disabled = false;
          input.focus();
        });
    };

    launcher.addEventListener("click", function () {
      setOpen(true);
    });
    dock.querySelector("[data-chat-close]").addEventListener("click", function () {
      setOpen(false);
    });
    back.addEventListener("click", showList);
    panel.addEventListener("keydown", function (event) {
      if (event.key === "Escape") {
        setOpen(false);
      }
    });
    form.addEventListener("submit", function (event) {
      event.preventDefault();
      reply();
    });
    submitOnEnter(input, reply);
    window.setInterval(function () {
      if (state.open && visible()) {
        pollThread();
      }
    }, 4000);
    window.setInterval(refreshInbox, 15000);
    document.addEventListener("visibilitychange", refreshInbox);
    refreshInbox();
  }
  var board = document.querySelector("[data-ad-board]");
  var placeForm = document.querySelector("[data-place-form]");
  var moveForm = document.querySelector("[data-move-form]");
  if (board && placeForm && moveForm) {
    var drag = null;
    var zoneAt = function (x, y) {
      var target = document.elementFromPoint(x, y);
      return target ? target.closest("[data-zone]") : null;
    };
    var mark = function (zone) {
      board.querySelectorAll(".board-zone.is-over").forEach(function (node) {
        if (node !== zone) {
          node.classList.remove("is-over");
        }
      });
      if (zone) {
        zone.classList.add("is-over");
      }
    };
    var finish = function (event, drop) {
      if (!drag) {
        return;
      }
      var current = drag;
      drag = null;
      document.removeEventListener("pointermove", onMove);
      document.removeEventListener("pointerup", onUp);
      document.removeEventListener("pointercancel", onCancel);
      if (current.ghost) {
        current.ghost.remove();
      }
      current.item.classList.remove("is-dragging");
      board.classList.remove("is-dragging");
      mark(null);
      if (!drop || !current.moved) {
        return;
      }
      var zone = zoneAt(event.clientX, event.clientY);
      if (!zone || zone.contains(current.item)) {
        return;
      }
      if (current.item.dataset.placement) {
        moveForm.action = moveForm.dataset.base + current.item.dataset.placement + "/move";
        moveForm.elements.zone.value = zone.dataset.zone;
        moveForm.submit();
      } else {
        placeForm.elements.ad.value = current.item.dataset.ad;
        placeForm.elements.zone.value = zone.dataset.zone;
        placeForm.submit();
      }
    };
    var onMove = function (event) {
      if (!drag) {
        return;
      }
      var dx = event.clientX - drag.x;
      var dy = event.clientY - drag.y;
      if (!drag.moved && Math.abs(dx) + Math.abs(dy) < 6) {
        return;
      }
      if (!drag.moved) {
        drag.moved = true;
        drag.ghost = drag.item.cloneNode(true);
        drag.ghost.classList.add("ad-ghost");
        drag.ghost.style.width = drag.item.offsetWidth + "px";
        document.body.appendChild(drag.ghost);
        drag.item.classList.add("is-dragging");
        board.classList.add("is-dragging");
      }
      event.preventDefault();
      drag.ghost.style.transform = "translate(" + (event.clientX - drag.offsetX) + "px, " + (event.clientY - drag.offsetY) + "px)";
      mark(zoneAt(event.clientX, event.clientY));
    };
    var onUp = function (event) {
      finish(event, true);
    };
    var onCancel = function (event) {
      finish(event, false);
    };
    board.addEventListener("pointerdown", function (event) {
      var item = event.target.closest("[data-drag]");
      if (!item || event.button > 0 || event.target.closest("button, form, a, input, select")) {
        return;
      }
      var box = item.getBoundingClientRect();
      drag = { item: item, x: event.clientX, y: event.clientY, offsetX: event.clientX - box.left, offsetY: event.clientY - box.top, moved: false, ghost: null };
      document.addEventListener("pointermove", onMove);
      document.addEventListener("pointerup", onUp);
      document.addEventListener("pointercancel", onCancel);
    });
    board.addEventListener("dragstart", function (event) {
      event.preventDefault();
    });
  }
})();
