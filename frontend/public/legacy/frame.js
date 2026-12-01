"use strict";

/* 画面の枠（サイドパネル・メニュー・テーマ） */

import "./data.js"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.js を参照）

(() => {
  const $ = (selector) => document.querySelector(selector);

  /* ---------- テーマ（ライト / ダーク / システム） ---------- */

  const THEME_KEY = "mixsim-theme"; // app/layout.tsx の THEME_SCRIPT と同じキー
  const isTheme = (value) => value === "light" || value === "dark";
  const themeButtons = document.querySelectorAll(".menu-theme-option");

  function storedTheme() {
    try {
      const value = window.localStorage.getItem(THEME_KEY);
      return isTheme(value) ? value : null;
    } catch {
      return null;
    }
  }

  function themeChoice() {
    const applied = document.documentElement.dataset.theme;
    return storedTheme() ?? (isTheme(applied) ? applied : "system");
  }

  function renderThemeChoice() {
    const choice = themeChoice();
    themeButtons.forEach((button) => {
      button.setAttribute("aria-checked", String(button.dataset.themeValue === choice));
    });
  }

  function selectTheme(value) {
    if (isTheme(value)) document.documentElement.dataset.theme = value;
    else delete document.documentElement.dataset.theme;
    try {
      if (isTheme(value)) window.localStorage.setItem(THEME_KEY, value);
      else window.localStorage.removeItem(THEME_KEY);
    } catch {
      // 保存できなければ、このページの間だけ有効
    }
    renderThemeChoice();
  }

  themeButtons.forEach((button) => {
    button.addEventListener("click", () => selectTheme(button.dataset.themeValue));
  });

  /* ---------- サイドパネル ---------- */

  // 1024px 以上は開閉と細い帯、未満は本文に重ねて開く
  const wideQuery = window.matchMedia("(min-width: 1024px)");
  const sidebar = $(".app-sidebar");
  const railOpen = $(".app-rail-open");
  const closeButton = $("#sidebar-close");
  const openButton = $("#sidebar-open");
  const drawerOpener = $("#drawer-open");
  const scrim = $(".app-scrim");
  let open = true;
  let drawerOpen = false;

  function renderSidebar() {
    const wide = wideQuery.matches;
    if (wide) drawerOpen = false;
    const rail = wide && !open;
    sidebar.dataset.open = rail ? "false" : "true";
    sidebar.dataset.drawer = drawerOpen ? "open" : "closed";
    railOpen.hidden = !rail;
    closeButton.hidden = rail;
    openButton.hidden = !rail;
    scrim.hidden = !drawerOpen;
    drawerOpener.setAttribute("aria-expanded", String(drawerOpen));
  }

  function toggle(next) {
    open = next;
    renderSidebar();
    (open ? closeButton : openButton).focus();
  }

  function openDrawer() {
    drawerOpen = true;
    renderSidebar();
    closeButton.focus();
  }

  function closeDrawer(refocus) {
    drawerOpen = false;
    renderSidebar();
    if (refocus) drawerOpener.focus();
  }

  closeButton.addEventListener("click", () => {
    if (wideQuery.matches) toggle(false);
    else closeDrawer(true);
  });
  openButton.addEventListener("click", () => toggle(true));
  railOpen.addEventListener("click", () => toggle(true));
  drawerOpener.addEventListener("click", openDrawer);
  scrim.addEventListener("click", () => closeDrawer(true));
  sidebar.addEventListener("keydown", (event) => {
    if (event.key !== "Escape" || !drawerOpen) return;
    if (event.target.closest('[role="menu"]')) return;
    event.preventDefault();
    closeDrawer(true);
  });
  // 重ねたパネルで行き先を選んだら、閉じて本文へ移る
  sidebar.addEventListener("click", (event) => {
    if (!drawerOpen || !event.target.closest('[data-section], .app-brand-link, #new-chat, .side-history__open')) return;
    closeDrawer(false);
    $("#main").focus();
  });
  wideQuery.addEventListener("change", renderSidebar);

  /* ---------- 左下のメニュー（テーマ・ログイン） ---------- */

  const menuButton = $(".menu-button");
  const menu = $(".menu-popup");
  const menuItems = () => [...menu.querySelectorAll('[role^="menuitem"]')];

  function setMenu(next) {
    menu.hidden = !next;
    menuButton.setAttribute("aria-expanded", String(next));
    if (next) menuItems()[0]?.focus();
  }

  menuButton.addEventListener("click", () => setMenu(menu.hidden));
  document.addEventListener("mousedown", (event) => {
    if (menu.hidden) return;
    if (!menu.contains(event.target) && !menuButton.contains(event.target)) setMenu(false);
  });
  menu.addEventListener("keydown", (event) => {
    const items = menuItems();
    const index = items.indexOf(document.activeElement);
    if (event.key === "Escape") {
      event.preventDefault();
      setMenu(false);
      menuButton.focus();
    } else if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      const step = event.key === "ArrowDown" ? 1 : -1;
      items[(index + step + items.length) % items.length]?.focus();
    } else if (event.key === "Tab") {
      setMenu(false);
    }
  });

  /* ---------- ログアウト（Better Auth の /api/auth/sign-out）。ログインは /login の画面 ---------- */

  const logoutButton = menu.querySelector('[data-auth="logout"]');
  logoutButton?.addEventListener("click", async () => {
    const authMessage = $("#menu-auth-message");
    logoutButton.disabled = true;
    authMessage.hidden = true;
    try {
      const response = await fetch("/api/auth/sign-out", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
      if (!response.ok) throw new Error("sign-out");
      window.location.reload();
    } catch {
      logoutButton.disabled = false;
      authMessage.textContent = "ログアウトできませんでした。もう一度お試しください";
      authMessage.hidden = false;
    }
  });

  renderThemeChoice();
  renderSidebar();
})();
