(function () {
  "use strict";
  if (window.__ufiFileManagerLoaded) return;
  window.__ufiFileManagerLoaded = true;
  var P = "ufifm-";
  var host = location.hostname || "192.168.0.1";
  if (host.indexOf(":") !== -1 && host.charAt(0) !== "[") host = "[" + host + "]";
  var BASE = "http://" + host + ":8687/";
  var displayHost = host.replace(/^\[|\]$/g, "");
  var modal = null;
  var lastFocus = null;

  function addStyle() {
    if (document.getElementById(P + "style")) return;
    var st = document.createElement("style");
    st.id = P + "style";
    st.textContent = [
      ".ufifm-overlay{position:fixed;inset:0;z-index:2147483000;background:rgba(1,8,15,.8);-webkit-backdrop-filter:blur(4px);backdrop-filter:blur(4px);display:flex;align-items:center;justify-content:center;padding:20px;box-sizing:border-box}",
      ".ufifm-overlay[hidden]{display:none!important}",
      ".ufifm-overlay *,.ufifm-overlay *:before,.ufifm-overlay *:after{box-sizing:border-box}",
      ".ufifm-card{width:min(1080px,100%);height:min(88vh,860px);height:min(88dvh,860px);background:#071522;border:1px solid #234965;border-radius:14px;overflow:hidden;display:flex;flex-direction:column;box-shadow:0 28px 80px rgba(0,0,0,.58);animation:ufifm-in .13s ease-out}",
      "@keyframes ufifm-in{from{opacity:0;transform:translateY(5px) scale(.99)}to{opacity:1;transform:none}}",
      ".ufifm-head{min-height:54px;display:flex;align-items:center;justify-content:space-between;gap:12px;padding:8px 12px 8px 18px;background:linear-gradient(180deg,#0f2538,#0a1b2b);border-bottom:1px solid #1c3a52;flex:none}",
      ".ufifm-title{display:flex;align-items:center;gap:10px;font:650 16px/1.3 system-ui,-apple-system,'Segoe UI','Microsoft YaHei',sans-serif;color:#e7f1fa;letter-spacing:.03em;white-space:nowrap}",
      ".ufifm-title:before{content:'';display:inline-block;width:4px;height:20px;border-radius:3px;background:#39b9ef;box-shadow:0 0 12px rgba(57,185,239,.32)}",
      ".ufifm-right{display:flex;align-items:center;gap:8px;min-width:0}",
      ".ufifm-link{font:12px/1.4 ui-monospace,SFMono-Regular,Consolas,monospace;color:#8bd9f8;text-decoration:none;border:1px solid #234965;border-radius:999px;padding:4px 11px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;max-width:42vw;transition:background .15s,color .15s}",
      ".ufifm-link:hover{background:rgba(57,185,239,.12);color:#d2f1ff;border-color:#3586b2}",
      ".ufifm-close{appearance:none;border:1px solid #3d5469;border-radius:8px;min-height:32px;padding:4px 12px;background:#17314a;color:#ffd7da;font:500 13px/1.4 system-ui,-apple-system,'Segoe UI','Microsoft YaHei',sans-serif;cursor:pointer;white-space:nowrap;transition:background .15s,border-color .15s}",
      ".ufifm-close:hover{background:#7e303a;border-color:#c85561;color:#fff}",
      ".ufifm-close:focus-visible,.ufifm-link:focus-visible{outline:2px solid #55cbff;outline-offset:2px}",
      ".ufifm-os{display:inline-flex;align-items:center;justify-content:center;min-height:32px;padding:4px 10px;border:1px solid #2d6b8a;border-radius:8px;background:#123d55;color:#c8efff;text-decoration:none;font:500 12px/1.4 system-ui,-apple-system,'Segoe UI','Microsoft YaHei',sans-serif;white-space:nowrap;transition:background .15s,border-color .15s,color .15s,transform .08s}",
      ".ufifm-os:hover{background:#185675;border-color:#48b5df;color:#fff}",
      ".ufifm-os:active{transform:translateY(1px)}",
      ".ufifm-os:focus-visible{outline:2px solid #55cbff;outline-offset:2px}",
      "@media(max-width:820px){.ufifm-head{flex-wrap:wrap}.ufifm-right{flex-wrap:wrap;justify-content:flex-end}}",
      "@media(max-width:560px){.ufifm-os{font-size:11px;padding:3px 8px;min-height:29px}}",
      ".ufifm-frame{display:block;width:100%;flex:1 1 auto;min-height:0;border:0;background:#06111d}",
      "@media(max-width:560px){.ufifm-overlay{padding:8px}.ufifm-card{height:92vh;height:92dvh;border-radius:11px}.ufifm-head{padding:7px 8px 7px 12px;gap:6px}.ufifm-title{font-size:15px;gap:7px}.ufifm-link{font-size:11px;padding:4px 8px;max-width:45vw}.ufifm-close{padding:4px 9px}}",
      "@media(prefers-reduced-motion:reduce){.ufifm-card{animation:none}}"
    ].join("");
    document.head.appendChild(st);
  }

  function makeDialog() {
    modal = document.createElement("div");
    modal.id = P + "overlay";
    modal.className = "ufifm-overlay";
    modal.setAttribute("role", "dialog");
    modal.setAttribute("aria-modal", "true");
    modal.setAttribute("aria-label", "文件管理");
    modal.hidden = true;
    modal.innerHTML = '<div class="ufifm-card"><div class="ufifm-head"><div class="ufifm-title">文件管理</div><div class="ufifm-right"><a class="ufifm-os" id="ufifm-shortcut-windows" href="'+BASE+'shortcuts/windows" title="Windows：下载后双击运行一次，自动在桌面创建「F50 Pro - 机内存储」快捷方式">Windows 桌面快捷方式</a><a class="ufifm-os" id="ufifm-shortcut-macos" href="'+BASE+'shortcuts/macos" title="苹果电脑：解压下载的压缩包，双击其中的 .command 文件，自动在桌面创建快捷方式">苹果电脑 桌面快捷方式</a><a class="ufifm-link" target="_blank" rel="noopener" title="在新窗口打开独立文件管理页面"></a><button type="button" class="ufifm-close">× 关闭</button></div></div><iframe class="ufifm-frame" title="文件管理 · 机内存储" allow="fullscreen"></iframe></div>';
    var link = modal.querySelector(".ufifm-link");
    link.href = BASE;
    link.textContent = displayHost + ":8687" + " ↗";
    var close = modal.querySelector(".ufifm-close");
    close.id = P + "close";
    close.addEventListener("click", closeDialog);
    modal.addEventListener("mousedown", function (ev) { if (ev.target === modal) closeDialog(); });
    document.addEventListener("keydown", function (ev) { if (ev.key === "Escape" && modal && !modal.hidden) { ev.preventDefault(); closeDialog(); } });
    document.body.appendChild(modal);
  }

  function openDialog() {
    if (!modal) makeDialog();
    lastFocus = document.activeElement;
    var frame = modal.querySelector(".ufifm-frame");
    modal.hidden = false;
    if (frame.getAttribute("src") !== BASE) frame.setAttribute("src", BASE);
    var close = modal.querySelector(".ufifm-close");
    if (close) close.focus({ preventScroll: true });
  }

  function closeDialog() {
    if (!modal || modal.hidden) return;
    modal.hidden = true;
    var frame = modal.querySelector(".ufifm-frame");
    if (frame) frame.setAttribute("src", "about:blank");
    if (lastFocus && lastFocus.focus) { try { lastFocus.focus({ preventScroll: true }); } catch (e) {} }
  }

  function init() {
    var host = document.getElementById("PLUGIN_SETTING");
    if (!host || !host.parentElement) return false;
    if (document.getElementById(P + "entry")) return true;
    addStyle();
    var entry = document.createElement("button");
    entry.type = "button";
    entry.id = P + "entry";
    entry.className = "btn";
    entry.textContent = "文件管理";
    entry.title = "管理机内存储中的文件";
    entry.addEventListener("click", openDialog);
    host.parentElement.appendChild(entry);
    return true;
  }

  if (!init()) {
    var tries = 0;
    var wait = window.setInterval(function () {
      tries += 1;
      if (init() || tries >= 80) window.clearInterval(wait);
    }, 250);
  }
})();