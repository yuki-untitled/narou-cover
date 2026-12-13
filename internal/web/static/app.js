// 画像の貼り付け（⌘V / Ctrl+V）とドラッグ&ドロップで表紙にする。画像の大きさを表示する。
(() => {
  "use strict";

  // 画像の大きさ（縦が小さいものは目立たせる）。htmx で後から入った画像にも効くよう、捕捉の段階で拾う
  document.addEventListener("load", (e) => {
    const img = e.target;
    if (!(img instanceof HTMLImageElement) || !img.closest(".sized-scope, #current")) return;
    let tag = img.parentElement.querySelector(":scope > .size");
    if (!tag) {
      tag = document.createElement("span");
      tag.className = "size";
      img.after(tag);
    }
    if (img.dataset.max) {
      // 一覧には小さい画像を出している。保存するときは大きい画像（この大きさまで）を取ってくる
      tag.textContent = `最大 ${img.dataset.max}`;
      tag.classList.remove("small");
      return;
    }
    tag.textContent = `${img.naturalWidth}×${img.naturalHeight}`;
    tag.classList.toggle("small", img.naturalHeight < 1000);
  }, true);

  const zone = document.querySelector("[data-upload]");
  if (!zone) return;
  const endpoint = zone.dataset.upload;

  async function upload(file) {
    if (!file || !file.type.startsWith("image/")) return;
    if (!confirm("この画像を表紙にしますか？")) return;
    const fd = new FormData();
    fd.append("file", file, file.name || "pasted.png");
    zone.classList.add("busy");
    try {
      const res = await fetch(endpoint, { method: "POST", body: fd });
      const doc = new DOMParser().parseFromString(await res.text(), "text/html");
      const current = doc.getElementById("current");
      if (current) {
        document.getElementById("current").innerHTML = current.innerHTML;
        current.remove();
      }
      document.getElementById("result").innerHTML = doc.body.innerHTML;
      window.scrollTo({ top: 0, behavior: "smooth" });
    } catch (err) {
      document.getElementById("result").textContent = `送れませんでした: ${err}`;
    } finally {
      zone.classList.remove("busy");
    }
  }

  // ブラウザで「画像をコピー」したものを、この画面のどこでも貼り付けられる（文字の貼り付けには反応しない）
  document.addEventListener("paste", (e) => {
    for (const item of Array.from(e.clipboardData?.items ?? [])) {
      if (item.type.startsWith("image/")) {
        e.preventDefault();
        upload(item.getAsFile());
        return;
      }
    }
  });

  zone.addEventListener("dragover", (e) => { e.preventDefault(); zone.classList.add("over"); });
  zone.addEventListener("dragleave", () => zone.classList.remove("over"));
  zone.addEventListener("drop", (e) => {
    e.preventDefault();
    zone.classList.remove("over");
    upload(e.dataTransfer.files[0]);
  });
})();
