"use strict";

(function () {
  const status = document.getElementById("status");
  const screen = document.getElementById("screen");
  const bar = document.getElementById("bar");
  const text = document.getElementById("text");
  const size = {
    width: Math.round(document.documentElement.clientWidth),
    height: Math.round(window.innerHeight - bar.offsetHeight - status.offsetHeight),
  };
  const socket = new WebSocket(`wss://${location.host}/upwork/login/ws`);
  socket.binaryType = "blob";
  let frameURL = null;
  let ended = false;

  function send(msg) {
    if (socket.readyState === WebSocket.OPEN) {
      socket.send(JSON.stringify(msg));
    }
  }

  // point maps a point on the shown image to the browser screen.
  function point(ev) {
    const box = screen.getBoundingClientRect();
    const sx = (screen.naturalWidth || size.width) / box.width;
    const sy = (screen.naturalHeight || size.height) / box.height;
    return { x: (ev.clientX - box.left) * sx, y: (ev.clientY - box.top) * sy };
  }

  socket.addEventListener("open", () => {
    status.textContent = "Log in to Upwork below. Tap a field, type in the box at the bottom and press Send.";
    send({ type: "size", width: size.width, height: Math.max(size.height, 320) });
  });
  socket.addEventListener("message", (ev) => {
    if (typeof ev.data === "string") {
      const msg = JSON.parse(ev.data);
      if (msg.type === "done") {
        ended = true;
        status.textContent = `${msg.text} You can close this page.`;
      }
      return;
    }
    const next = URL.createObjectURL(ev.data);
    screen.src = next;
    if (frameURL) {
      URL.revokeObjectURL(frameURL);
    }
    frameURL = next;
  });
  socket.addEventListener("close", () => {
    if (!ended) {
      status.textContent = "The connection to the board browser ended. Reload the page to connect again.";
    }
  });

  screen.addEventListener("pointerup", (ev) => {
    const p = point(ev);
    send({ type: "click", x: p.x, y: p.y });
  });
  screen.addEventListener("wheel", (ev) => {
    ev.preventDefault();
    const p = point(ev);
    send({ type: "scroll", x: p.x, y: p.y, dy: ev.deltaY });
  }, { passive: false });
  bar.addEventListener("submit", (ev) => {
    ev.preventDefault();
    if (text.value !== "") {
      send({ type: "text", text: text.value });
      text.value = "";
    }
  });
  bar.querySelectorAll("button[data-key]").forEach((button) => {
    button.addEventListener("click", () => send({ type: "key", key: button.dataset.key }));
  });
})();
