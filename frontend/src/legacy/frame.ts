"use strict";

/* 画面の枠（サイドパネル・メニュー・テーマ） */

import "./data.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { closestOf, find, isInside } from "./dom.ts";

(() => {
  /* ---------- テーマ（ライト / ダーク / システム） ---------- */

  const THEME_KEY = "mixsim-theme"; // app/layout.tsx の THEME_SCRIPT と同じキー
  const isTheme = (value: string | null | undefined): value is "light" | "dark" => value === "light" || value === "dark";
  const themeButtons = document.querySelectorAll<HTMLElement>(".menu-theme-option");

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

  // ログインしていないときの左下は、メニューでなく、押すごとに ライト → ダーク → システム と替わる 1 つのボタン
  const themeCycle = document.querySelector<HTMLElement>("[data-theme-cycle]");
  const THEME_LABEL = { light: "ライト", dark: "ダーク", system: "システム" } as const;
  const NEXT_THEME = { light: "dark", dark: "system", system: "light" } as const;

  function renderThemeChoice() {
    const choice = themeChoice();
    themeButtons.forEach((button) => {
      button.setAttribute("aria-checked", String(button.dataset.themeValue === choice));
    });
    themeCycle?.setAttribute("data-choice", choice);
    themeCycle?.setAttribute("aria-label", `テーマを切り替える（${THEME_LABEL[choice]}）`);
  }

  function selectTheme(value: string | undefined) {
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
  themeCycle?.addEventListener("click", () => selectTheme(NEXT_THEME[themeChoice()]));

  /* ---------- サイドパネル ---------- */

  // 1024px 以上は開閉と細い帯、未満は本文に重ねて開く
  const wideQuery = window.matchMedia("(min-width: 1024px)");
  const sidebar = find<HTMLElement>(".app-sidebar");
  const railOpen = find<HTMLElement>(".app-rail-open");
  const closeButton = find<HTMLElement>("#sidebar-close");
  const openButton = find<HTMLElement>("#sidebar-open");
  const drawerOpener = find<HTMLElement>("#drawer-open");
  const scrim = find<HTMLElement>(".app-scrim");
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

  function toggle(next: boolean) {
    open = next;
    renderSidebar();
    (open ? closeButton : openButton).focus();
  }

  function openDrawer() {
    drawerOpen = true;
    renderSidebar();
    closeButton.focus();
  }

  function closeDrawer(refocus: boolean) {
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
    if (closestOf(event.target, '[role="menu"]')) return;
    event.preventDefault();
    closeDrawer(true);
  });
  // 重ねたパネルで行き先を選んだら、閉じて本文へ移る
  sidebar.addEventListener("click", (event) => {
    if (!drawerOpen || !closestOf(event.target, '[data-section], .app-brand-link, #new-chat, .side-history__open')) return;
    closeDrawer(false);
    find<HTMLElement>("#main").focus();
  });
  wideQuery.addEventListener("change", renderSidebar);

  /* ---------- 左下（ログイン中はメニュー。そうでなければ、ログインのリンクとテーマのボタン） ---------- */

  // ログイン中だけ、アカウントのメニュー（テーマ・ログアウト）がある。ログインしていなければ、行はログインのリンクで、メニューは無い
  const menuButton = document.querySelector<HTMLElement>(".menu-button");
  const menu = document.querySelector<HTMLElement>(".menu-popup");
  if (menuButton && menu) wireMenu(menuButton, menu);

  function wireMenu(menuButton: HTMLElement, menu: HTMLElement) {
    const menuItems = () => [...menu.querySelectorAll<HTMLElement>('[role^="menuitem"]')];

    function setMenu(next: boolean) {
      menu.hidden = !next;
      menuButton.setAttribute("aria-expanded", String(next));
      if (next) menuItems()[0]?.focus();
    }

    menuButton.addEventListener("click", () => setMenu(menu.hidden === true));
    document.addEventListener("mousedown", (event) => {
      if (menu.hidden) return;
      if (!isInside(menu, event.target) && !isInside(menuButton, event.target)) setMenu(false);
    });
    menu.addEventListener("keydown", (event) => {
      const items = menuItems();
      const index = items.findIndex((item) => item === document.activeElement);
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
  }

  /* ---------- ログアウト（セッション Cookie を消す /api/auth/sign-out）。ログインは /login の画面 ---------- */

  const logoutButton = menu?.querySelector<HTMLButtonElement>('[data-auth="logout"]');
  logoutButton?.addEventListener("click", async () => {
    const authMessage = find<HTMLElement>("#menu-auth-message");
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
