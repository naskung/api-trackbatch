(function () {
  "use strict";

  document.querySelectorAll("[data-auto-submit]").forEach(function (el) {
    el.addEventListener("change", function () {
      el.form.submit();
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
    area.addEventListener("keydown", function (event) {
      if (event.key === "Enter" && !event.shiftKey && !event.isComposing) {
        event.preventDefault();
        if (area.value.trim() !== "") {
          area.form.requestSubmit();
        }
      }
    });
  });

  var refresh = document.querySelector("[data-refresh]");
  if (refresh) {
    var seconds = parseInt(refresh.getAttribute("data-refresh"), 10) || 30;
    window.setInterval(function () {
      if (document.visibilityState === "visible") {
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
    var add = function (message) {
      var item = document.createElement("li");
      item.className = "msg msg-" + (message.from === "admin" ? "admin" : "visitor");
      var meta = document.createElement("span");
      meta.className = "msg-meta";
      meta.textContent = (message.from === "admin" ? message.admin || "" : visitor) + " · " + message.at;
      item.appendChild(meta);
      item.appendChild(document.createTextNode(message.body));
      log.appendChild(item);
    };
    var poll = function () {
      if (busy || document.visibilityState !== "visible") {
        return;
      }
      busy = true;
      fetch(url + "?after=" + last, { credentials: "same-origin", headers: { Accept: "application/json" } })
        .then(function (response) {
          return response.ok ? response.json() : { messages: [] };
        })
        .then(function (data) {
          var messages = data.messages || [];
          messages.forEach(function (message) {
            if (message.id > last) {
              add(message);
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
})();
