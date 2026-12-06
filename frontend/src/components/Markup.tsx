// 画面の骨組み。中身は、読み込んだ後に src/legacy の JS が書き換える。
// 状態を持たせず、再描画もしないこと（JS が書き換えた DOM を、React が上書きしないように）。
// ログインは /login の画面。ログアウトは frame.js が /api/auth/sign-out を呼び、ページを読み直す。
import type { LoginUser } from "../lib/session.ts";

export function Markup({ user, conductivityTemperature }: { user: LoginUser | null; conductivityTemperature: number }) {
  const menuName = user ? "アカウントメニュー" : "ログイン";
  // 左下の行の中身（丸いアイコンと、表示名かメール。ログインしていなければ「ログイン」）
  const menuInner = (
    <>
      <span className="menu-icon" aria-hidden="true">
        <svg width="16" height="16" viewBox="1.5 1.9 17 17" fill="none" stroke="currentColor" strokeWidth="1.28" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <circle cx="10" cy="7" r="3.2" />
          <path d="M3.5 17c0-3.3 2.9-5.5 6.5-5.5s6.5 2.2 6.5 5.5" />
        </svg>
      </span>
      {" "}
      <span className="menu-label" aria-hidden="true">{user ? user.name ?? user.email : "ログイン"}</span>
    </>
  );
  return (
    <>
      <a href="#main" className="skip-link">本文へ移動</a>
      {" "}
      <div className="app">
        <div className="app-narrow-bar">
          <button type="button" className="app-icon-btn" id="drawer-open" aria-label="サイドパネルを開く" aria-expanded="false">
            <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <rect x="2.5" y="3.5" width="15" height="13" rx="2" />
              <path d="M8 3.5v13" />
            </svg>
          </button>
          {" "}
          <span className="narrow-brand">MixSim</span>
        </div>
        {" "}
        <button type="button" className="app-scrim" aria-hidden="true" tabIndex={-1} hidden />
        {" "}
        <aside className="app-sidebar" data-open="true" data-drawer="closed">
          <button type="button" className="app-rail-open" aria-hidden="true" tabIndex={-1} hidden />
          {" "}
          <nav className="app-rail" aria-label="画面の分類">
            <div className="app-brand-row">
              <a href="#main" className="app-rail-btn app-rail-logo app-brand-link" data-tip="MixSim">
                <svg className="app-brand-icon" width="24" height="24" viewBox="1 0.5 30 30" aria-hidden="true">
                  <g fill="currentColor">
                    <path d="M16 0.5 L16.87 2.53 L18.9 3.4 L16.87 4.27 L16 6.3 L15.13 4.27 L13.1 3.4 L15.13 2.53Z" />
                    <path d="M9 3.4 L9.6 4.8 L11 5.4 L9.6 6 L9 7.4 L8.4 6 L7 5.4 L8.4 4.8Z" />
                    <path d="M23 3.4 L23.6 4.8 L25 5.4 L23.6 6 L23 7.4 L22.4 6 L21 5.4 L22.4 4.8Z" />
                    <path d="M4.2 9.6 L4.62 10.58 L5.6 11 L4.62 11.42 L4.2 12.4 L3.78 11.42 L2.8 11 L3.78 10.58Z" />
                    <path d="M27.8 9.6 L28.22 10.58 L29.2 11 L28.22 11.42 L27.8 12.4 L27.38 11.42 L26.4 11 L27.38 10.58Z" />
                  </g>
                  <g transform="translate(4.16 6.3) scale(0.74)">
                    <mask id="brand-mask-1">
                      <rect width="32" height="32" fill="white" />
                      <g fill="none" stroke="black" strokeWidth="1.5" strokeLinecap="round">
                        <path d="M16 19 V9.5" />
                        <path d="M16 16.5 L11 11.5" />
                        <path d="M16 16.5 L21 11.5" />
                      </g>
                    </mask>
                    <g fill="currentColor" mask="url(#brand-mask-1)">
                      <circle cx="16" cy="11.5" r="7.5" />
                      <circle cx="9" cy="14" r="5.5" />
                      <circle cx="23" cy="14" r="5.5" />
                      <circle cx="11.5" cy="8" r="5" />
                      <circle cx="20.5" cy="8" r="5" />
                      <path d="M14 17 H18 L19.2 28.5 H12.8Z" />
                    </g>
                  </g>
                  <path d="M7 29.4 Q16 26.6 25 29.4" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
                </svg>
                {" "}
                <span className="app-rail-label app-brand-name">MixSim</span>
              </a>
              {" "}
              <button type="button" className="app-icon-btn" id="sidebar-close" aria-label="サイドパネルを閉じる" aria-expanded="true">
                <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <rect x="2.5" y="3.5" width="15" height="13" rx="2" />
                  <path d="M8 3.5v13" />
                </svg>
              </button>
              {" "}
              <button type="button" className="app-rail-btn app-rail-logo app-open-btn" id="sidebar-open" aria-label="サイドパネルを開く" aria-expanded="false" data-tip="サイドパネルを開く" hidden>
                <svg className="app-brand-icon" width="24" height="24" viewBox="1 0.5 30 30" aria-hidden="true">
                  <g fill="currentColor">
                    <path d="M16 0.5 L16.87 2.53 L18.9 3.4 L16.87 4.27 L16 6.3 L15.13 4.27 L13.1 3.4 L15.13 2.53Z" />
                    <path d="M9 3.4 L9.6 4.8 L11 5.4 L9.6 6 L9 7.4 L8.4 6 L7 5.4 L8.4 4.8Z" />
                    <path d="M23 3.4 L23.6 4.8 L25 5.4 L23.6 6 L23 7.4 L22.4 6 L21 5.4 L22.4 4.8Z" />
                    <path d="M4.2 9.6 L4.62 10.58 L5.6 11 L4.62 11.42 L4.2 12.4 L3.78 11.42 L2.8 11 L3.78 10.58Z" />
                    <path d="M27.8 9.6 L28.22 10.58 L29.2 11 L28.22 11.42 L27.8 12.4 L27.38 11.42 L26.4 11 L27.38 10.58Z" />
                  </g>
                  <g transform="translate(4.16 6.3) scale(0.74)">
                    <mask id="brand-mask-2">
                      <rect width="32" height="32" fill="white" />
                      <g fill="none" stroke="black" strokeWidth="1.5" strokeLinecap="round">
                        <path d="M16 19 V9.5" />
                        <path d="M16 16.5 L11 11.5" />
                        <path d="M16 16.5 L21 11.5" />
                      </g>
                    </mask>
                    <g fill="currentColor" mask="url(#brand-mask-2)">
                      <circle cx="16" cy="11.5" r="7.5" />
                      <circle cx="9" cy="14" r="5.5" />
                      <circle cx="23" cy="14" r="5.5" />
                      <circle cx="11.5" cy="8" r="5" />
                      <circle cx="20.5" cy="8" r="5" />
                      <path d="M14 17 H18 L19.2 28.5 H12.8Z" />
                    </g>
                  </g>
                  <path d="M7 29.4 Q16 26.6 25 29.4" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
                </svg>
                {" "}
                <span className="app-open-icon">
                  <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                    <rect x="2.5" y="3.5" width="15" height="13" rx="2" />
                    <path d="M8 3.5v13" />
                  </svg>
                </span>
              </button>
            </div>
            {" "}
            {/*
配合マスタ・材料マスタ・物性データのアイコンは Lucide の flask-conical・database・chart-line（ガイドモードは list-checks。新しい会話・送信のアイコンは自作）。

ISC License

Copyright (c) 2026 Lucide Icons and Contributors

Permission to use, copy, modify, and/or distribute this software for any
purpose with or without fee is hereby granted, provided that the above
copyright notice and this permission notice appear in all copies.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.

database は Feather に由来するため、次の表記も適用されます。

The MIT License (MIT)

Copyright (c) 2013-present Cole Bemis

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
        
            */}
            {" "}
            <button type="button" className="app-rail-btn app-rail-new" id="new-chat" data-tip="新しい会話">
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" aria-hidden="true">
                <path d="M12 5v14M5 12h14" />
              </svg>
              {" "}
              <span className="app-rail-label">新しい会話</span>
            </button>
            {" "}
            {/* 会話の履歴（history.js） */}
            {" "}
            <section className="side-history" id="side-history" aria-labelledby="side-history-title" tabIndex={-1}>
              <h2 className="side-history__title" id="side-history-title">会話の履歴</h2>
              {" "}
              <p className="side-history__note" id="side-history-empty">会話をすると、ここに並びます。</p>
              {" "}
              <ul className="side-history__list" id="side-history-list" />
            </section>
            {" "}
            <hr className="app-rail-divider app-rail-divider--bottom" />
            {" "}
            <button type="button" className="app-rail-btn" data-section="mixes" data-tip="配合マスタ" aria-current="page">
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M14 2v6a2 2 0 0 0 .245.96l5.51 10.08A2 2 0 0 1 18 22H6a2 2 0 0 1-1.755-2.96l5.51-10.08A2 2 0 0 0 10 8V2" />
                <path d="M6.453 15h11.094" />
                <path d="M8.5 2h7" />
              </svg>
              {" "}
              <span className="app-rail-label">配合マスタ</span>
            </button>
            {" "}
            <button type="button" className="app-rail-btn" data-section="materials" data-tip="材料マスタ">
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <ellipse cx="12" cy="5" rx="9" ry="3" />
                <path d="M3 5V19A9 3 0 0 0 21 19V5" />
                <path d="M3 12A9 3 0 0 0 21 12" />
              </svg>
              {" "}
              <span className="app-rail-label">材料マスタ</span>
            </button>
            {" "}
            <button type="button" className="app-rail-btn" data-section="properties" data-tip="物性データ">
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M3 3v16a2 2 0 0 0 2 2h16" />
                <path d="m19 9-5 5-4-4-3 3" />
              </svg>
              {" "}
              <span className="app-rail-label">物性データ</span>
            </button>
          </nav>
          {" "}
          <div className="app-rail-foot">
            <div className={user ? "menu" : "menu menu--guest"}>
              {user ? (
              <div role="menu" aria-label="メニュー" className="menu-popup" id="menu-popup" hidden>
                {user ? <p className="menu-who">{user.email}</p> : null}
                <div role="group" aria-label="テーマ" className="menu-theme">
                  <span aria-hidden="true">テーマ</span>
                  {" "}
                  <span className="menu-theme-options">
                    <button type="button" role="menuitemradio" aria-checked="false" aria-label="ライト" title="ライト" className="menu-theme-option" data-theme-value="light">
                      <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                        <circle cx="10" cy="10" r="3.2" />
                        <path d="M10 2.5v2M10 15.5v2M2.5 10h2M15.5 10h2M4.7 4.7l1.4 1.4M13.9 13.9l1.4 1.4M4.7 15.3l1.4-1.4M13.9 6.1l1.4-1.4" />
                      </svg>
                    </button>
                    {" "}
                    <button type="button" role="menuitemradio" aria-checked="false" aria-label="ダーク" title="ダーク" className="menu-theme-option" data-theme-value="dark">
                      <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                        <path d="M16.5 11.6A6.8 6.8 0 0 1 8.4 3.5a6.8 6.8 0 1 0 8.1 8.1z" />
                      </svg>
                    </button>
                    {" "}
                    <button type="button" role="menuitemradio" aria-checked="true" aria-label="システム" title="システム" className="menu-theme-option" data-theme-value="system">
                      <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                        <rect x="2.5" y="3.5" width="15" height="10" rx="1.5" />
                        <path d="M7 17h6M10 13.5V17" />
                      </svg>
                    </button>
                  </span>
                </div>
                <button type="button" role="menuitem" className="menu-item" data-auth="logout">ログアウト</button>
                <p className="menu-note" id="menu-auth-message" role="alert" hidden />
              </div>
              ) : null}
              {" "}
              {user ? (
                <button type="button" className="menu-button menu-button--user" aria-haspopup="menu" aria-expanded="false" aria-controls="menu-popup" aria-label={menuName} data-tip="アカウントメニュー">
                  {menuInner}
                </button>
              ) : (
                <>
                  {/* ログインしていなければ、行そのものがログインのリンク（メニューを挟まない）。テーマは、右端のボタンで切り替える */}
                  <a className="menu-button" href="/login" aria-label={menuName} data-tip="ログイン">
                    {menuInner}
                  </a>
                  {" "}
                  <button type="button" className="theme-cycle" data-theme-cycle data-choice="system" aria-label="テーマを切り替える（システム）" title="テーマを切り替える">
                    <svg className="theme-cycle__icon theme-cycle__icon--light" width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                      <circle cx="10" cy="10" r="3.2" />
                      <path d="M10 2.5v2M10 15.5v2M2.5 10h2M15.5 10h2M4.7 4.7l1.4 1.4M13.9 13.9l1.4 1.4M4.7 15.3l1.4-1.4M13.9 6.1l1.4-1.4" />
                    </svg>
                    <svg className="theme-cycle__icon theme-cycle__icon--dark" width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                      <path d="M16.5 11.6A6.8 6.8 0 0 1 8.4 3.5a6.8 6.8 0 1 0 8.1 8.1z" />
                    </svg>
                    <svg className="theme-cycle__icon theme-cycle__icon--system" width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                      <rect x="2.5" y="3.5" width="15" height="10" rx="1.5" />
                      <path d="M7 17h6M10 13.5V17" />
                    </svg>
                  </button>
                </>
              )}
            </div>
          </div>
        </aside>
        {" "}
        <div className="app__column">
          <main id="main" className="app__main" tabIndex={-1}>
            <div className="home__tabs">
              <div className="result-area__bar">
                <div className="result-area__tabs" role="tablist" aria-label="配合マスタの画面" data-group="mixes">
                  <button type="button" role="tab" className="result-area__tab" id="tab-mix-list" data-tab="mix-list" aria-controls="tab-panel" aria-selected="true" tabIndex={0} data-domain-name="">コンクリート</button>
                </div>
                {" "}
                <div className="result-area__tabs" role="tablist" aria-label="物性データの画面" data-group="properties" hidden>
                  <button type="button" role="tab" className="result-area__tab" id="tab-property-list" data-tab="property-list" aria-controls="tab-panel" aria-selected="true" tabIndex={0}>特性</button>
                  {" "}
                  <button type="button" role="tab" className="result-area__tab" id="tab-compare" data-tab="compare" aria-controls="tab-panel" aria-selected="false" tabIndex={-1}>比較</button>
                  {" "}
                  <button type="button" role="tab" className="result-area__tab" id="tab-relation" data-tab="relation" aria-controls="tab-panel" aria-selected="false" tabIndex={-1}>相関グラフ</button>
                </div>
                {" "}
                <div className="result-area__tabs" role="tablist" aria-label="チャットの画面" data-group="simulate" hidden>
                  <button type="button" role="tab" className="result-area__tab" id="tab-simulate" data-tab="simulate" aria-controls="tab-panel" aria-selected="true" tabIndex={0}>回答</button>
                  {" "}
                  <button type="button" role="tab" className="result-area__tab" id="tab-reports" data-tab="reports" aria-controls="tab-panel" aria-selected="false" tabIndex={-1}>レポート</button>
                </div>
                {" "}
                <div className="result-area__tabs" role="tablist" aria-label="材料の種類" data-group="materials" hidden>
                  <button type="button" role="tab" className="result-area__tab" id="tab-materials-binder" data-tab="materials-binder" aria-controls="tab-panel" aria-selected="true" tabIndex={0}>結合材</button>
                  {" "}
                  <button type="button" role="tab" className="result-area__tab" id="tab-materials-filler" data-tab="materials-filler" aria-controls="tab-panel" aria-selected="false" tabIndex={-1}>骨材・充填材</button>
                  {" "}
                  <button type="button" role="tab" className="result-area__tab" id="tab-materials-liquid" data-tab="materials-liquid" aria-controls="tab-panel" aria-selected="false" tabIndex={-1}>液体・添加剤</button>
                  {" "}
                  <button type="button" role="tab" className="result-area__tab" id="tab-materials-other" data-tab="materials-other" aria-controls="tab-panel" aria-selected="false" tabIndex={-1} hidden>その他</button>
                </div>
                {" "}
                {/* ガイドモードの切り替え */}
                {" "}
                <button type="button" className="guide-toggle" id="guide-toggle" aria-label="ガイドモード" aria-pressed="false" data-tip="ガイドモードを開始">
                  <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                    <path d="m3 17 2 2 4-4" />
                    <path d="m3 7 2 2 4-4" />
                    <path d="M13 6h8M13 12h8M13 18h8" />
                  </svg>
                </button>
              </div>
            </div>
            {" "}
            <div className="page">
              <h1 className="visually-hidden" id="page-title">配合マスタ</h1>
              {" "}
              {/* 物性データの分野（ボタンは script.js） */}
              {" "}
              <div className="domain-switch" id="domain-switch" role="group" aria-label="物性データの分野" hidden />
              {" "}
              <div className="page-lead">
                <h2 className="page-lead__heading" id="lead-heading" />
                {" "}
                <p id="lead-text" />
              </div>
              {" "}
              <div id="tab-panel" role="tabpanel" aria-labelledby="tab-mix-list">
                <p id="status" className="visually-hidden" role="status" />
                {" "}
                {/* 材料マスタ */}
                {" "}
                <div data-view="materials" hidden>
                  <div className="table-scroll">
                    <table className="ranking ranking--materials" id="materials-table" />
                  </div>
                </div>
                {" "}
                {/* 配合マスタ */}
                {" "}
                <div data-view="mix-list" hidden>
                  <div id="mixes-groups" />
                  {" "}
                  <p className="note table-note" id="mixes-note" />
                </div>
                {" "}
                {/* 物性データの一覧 */}
                {" "}
                <div data-view="property-list" hidden>
                  <div className="data-body">
                    <div className="data-toolbar">
                      <button type="button" className="chip data-maximize">全画面で表示</button>
                    </div>
                    {" "}
                    <div id="property-groups" />
                    {" "}
                    <p className="note table-note">{`比重・含水率・曲げ強度・静弾性係数・乾燥収縮・熱伝導率は4週の値。熱伝導率は絶乾・平均温度${conductivityTemperature}℃、気乾比重は計算値。`}</p>
                  </div>
                </div>
                {" "}
                {/* 比較 */}
                {" "}
                <div data-view="compare" hidden>
                  <div className="panel">
                    <div className="panel-head">
                      <h2 id="compare-title">性能の比較</h2>
                      {" "}
                      <div className="controls">
                        <div className="period" role="group" aria-label="種類" data-choices="propertyType" />
                        {" "}
                        <div className="period" role="group" aria-label="養生" data-choices="curing" />
                        {" "}
                        <div className="period" role="group" aria-label="材齢" data-choices="age" />
                      </div>
                    </div>
                    {" "}
                    <div className="table-scroll">
                      <table className="ranking ranking--metrics" id="compare-table" />
                    </div>
                    {" "}
                    <p className="note table-note" id="compare-note" />
                  </div>
                </div>
                {" "}
                {/* 相関グラフ */}
                {" "}
                <div data-view="relation" hidden>
                  <div className="controls controls--lead">
                    <div className="period" role="group" aria-label="種類" data-choices="propertyType" />
                    {" "}
                    <div className="period" role="group" aria-label="養生" data-choices="curing" />
                    {" "}
                    <div className="period" role="group" aria-label="材齢" data-choices="age" />
                  </div>
                  {" "}
                  <ul className="legend" id="legend" aria-label="点の色と配合" />
                  {" "}
                  <div className="panel">
                    <div className="panel-head">
                      <h2>比重と圧縮強度（N/mm²）</h2>
                    </div>
                    {" "}
                    <div className="chart" id="chart-strength" />
                    {" "}
                    <p className="note table-note" id="chart-strength-fit" hidden />
                  </div>
                  {" "}
                  <div className="panel">
                    <div className="panel-head">
                      <h2>{`比重と熱伝導率 ${conductivityTemperature}℃（W/(m·K)）`}</h2>
                    </div>
                    {" "}
                    <div className="chart" id="chart-conductivity" />
                    {" "}
                    <p className="note table-note" id="chart-conductivity-fit" hidden />
                  </div>
                  {" "}
                  <div className="panel">
                    <details className="table-view">
                      <summary>グラフの値を表で見る</summary>
                      {" "}
                      <div className="table-scroll">
                        <table className="ranking" id="relation-table" />
                      </div>
                    </details>
                  </div>
                </div>
                {" "}
                {/* 保温材（insulation.js） */}
                {" "}
                <div data-view="insulation-property-list" hidden>
                  <div className="data-body">
                    <div className="data-toolbar">
                      <button type="button" className="chip data-maximize">全画面で表示</button>
                    </div>
                    {" "}
                    <div id="insulation-tables" />
                  </div>
                </div>
                {" "}
                <div data-view="insulation-compare" hidden>
                  <div className="panel">
                    <div className="panel-head">
                      <h2 id="insulation-compare-title">性能の比較</h2>
                      {" "}
                      <div className="controls">
                        <div className="period" role="group" aria-label="種類" data-choices="insulationType" />
                      </div>
                    </div>
                    {" "}
                    <div className="table-scroll">
                      <table className="ranking ranking--metrics" id="insulation-compare-table" />
                    </div>
                    {" "}
                    <p className="note table-note">棒の長さは、この種類の最大値が基準です。</p>
                  </div>
                </div>
                {" "}
                <div data-view="insulation-relation" hidden>
                  <div className="controls controls--lead">
                    <div className="period" role="group" aria-label="種類" data-choices="insulationType" />
                  </div>
                  {" "}
                  <ul className="legend" id="insulation-legend" aria-label="点の色と保温材" />
                  {" "}
                  <div className="panel">
                    <div className="panel-head">
                      <h2 id="insulation-chart-conductivity-title" />
                    </div>
                    {" "}
                    <div className="chart" id="insulation-chart-conductivity" />
                  </div>
                  {" "}
                  <div className="panel">
                    <div className="panel-head">
                      <h2 id="insulation-chart-main-title" />
                    </div>
                    {" "}
                    <div className="chart" id="insulation-chart-main" />
                  </div>
                  {" "}
                  <div className="panel">
                    <details className="table-view">
                      <summary>グラフの値を表で見る</summary>
                      {" "}
                      <div className="table-scroll">
                        <table className="ranking" id="insulation-relation-table" />
                      </div>
                    </details>
                  </div>
                </div>
                {" "}
                {/* 表の全画面（wide-table.js） */}
                {" "}
                <dialog className="table-max" id="table-max" aria-label="表の全画面表示">
                  <div className="table-max__slot" />
                  {" "}
                  <p className="table-max__note">値はすべて架空です（実測値・規格値・製品値ではありません）。</p>
                </dialog>
                {" "}
                {/* 保存したレポート（localStorage だけ。ログインも DB も使わない） */}
                {" "}
                <div data-view="reports" hidden>
                  <div className="report-list" id="report-list" />
                </div>
                {" "}
                {/* チャット */}
                {" "}
                <div data-view="simulate" hidden>
                  <div className="chat" id="chat-log" />
                  {" "}
                  <div className="chat-dock">
                    <div id="chat-panel-slot" />
                    {" "}
                    <ol className="chat-trail" id="chat-trail" aria-label="決めた内容（押すと戻って直せます）" hidden />
                    {" "}
                    <form className="chat-composer" id="chat-composer">
                      <label htmlFor="chat-input" className="visually-hidden">メッセージを入力</label>
                      {" "}
                      <textarea id="chat-input" rows={1} maxLength={200} autoComplete="off" />
                      {" "}
                      <div className="chat-composer__bar">
                        <button type="submit" className="chat-send" id="chat-send" aria-label="送信" title="送信（Enter）" disabled>
                          <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                            <path d="M10 16V4M5 9l5-5 5 5" />
                          </svg>
                        </button>
                      </div>
                    </form>
                    {" "}
                    <p className="chat-guide-start">
                      <button type="button" className="chip" id="guide-start">ガイドモードで配合を考える</button>
                    </p>
                    {" "}
                    <p className="chat-dock__note" id="chat-note">値はすべて架空のサンプルです。</p>
                  </div>
                </div>
                {" "}
                <noscript>
                  <p className="panel">表示には JavaScript が必要です。ブラウザーの設定で有効にしてください。</p>
                </noscript>
              </div>
            </div>
          </main>
          {" "}
          <div className="page-notice">
            <p>値はすべて架空です（実測値・規格値・製品値ではありません）。</p>
            {" "}
            {/* アプリの説明・Google ログインの使いみち・プライバシーポリシー（Google の同意画面の条件で、ログインなしで見える所に置く） */}
            <p>
              MixSim は、材料の配合と物性を調べるアプリです。Google ログインは、材料を登録できる人の確認に使います。
              {" "}
              <a href="/privacy">プライバシーポリシー</a>
            </p>
          </div>
        </div>
        {" "}
        {/* 詳細の小窓（detail.js） */}
        {" "}
        <dialog className="detail" id="detail" aria-labelledby="detail-title">
          <div className="detail-head">
            <h2 id="detail-title" tabIndex={-1} />
            {" "}
            <div className="detail-head__actions">
              <button type="button" className="app-icon-btn" id="detail-toggle" aria-label="詳細の中身" aria-controls="detail-body" aria-expanded="true" title="畳む">
                <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <path d="m5 7.5 5 5 5-5" />
                </svg>
              </button>
            </div>
          </div>
          {" "}
          <div id="detail-body" />
        </dialog>
      </div>
    </>
  );
}
