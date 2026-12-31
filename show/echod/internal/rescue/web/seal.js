// Seals the Wi-Fi password for the device before the form is sent (seal.go). The password field has no name,
// so the browser never sends it as it is; it and the button work only once this script can seal.
"use strict";
(function () {
  var form = document.querySelector("form[data-key]");
  if (!form || !window.nacl || !window.TextEncoder) return;
  var secret = form.querySelector("[data-secret]");
  var button = form.querySelector("button");

  function fromBase64(text) {
    var raw = atob(text), bytes = new Uint8Array(raw.length);
    for (var i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i);
    return bytes;
  }

  function toBase64(bytes) {
    var raw = "";
    for (var i = 0; i < bytes.length; i++) raw += String.fromCharCode(bytes[i]);
    return btoa(raw);
  }

  secret.disabled = false;
  button.disabled = false;
  form.addEventListener("submit", function () {
    // The network's name goes into the seal with the password: the typed one, else the picked one, as sent.
    var other = form.elements.other.value, picked = form.elements.ssid;
    var name = other.trim() ? other : picked ? picked.value : "";
    var pair = nacl.box.keyPair(), nonce = nacl.randomBytes(24);
    var plain = new TextEncoder().encode(name + "\u0000" + secret.value);
    var box = nacl.box(plain, nonce, fromBase64(form.getAttribute("data-key")), pair.secretKey);
    var all = new Uint8Array(56 + box.length);
    all.set(pair.publicKey, 0);
    all.set(nonce, 32);
    all.set(box, 56);
    form.elements.sealed.value = toBase64(all);
  });
})();
