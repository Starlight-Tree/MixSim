// @vitest-environment jsdom
// 画面の JS の読み込みに失敗したときの文。入口（main.ts）は読み込まず、最初の画面を出す mixsimStart だけを差し替える
import { createElement } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { LegacyScripts } from './LegacyScripts.tsx';

vi.mock('../legacy/main.ts', () => ({}));

afterEach(() => {
  delete window.mixsimLoading;
  delete window.mixsimStart;
});

describe('LegacyScripts', () => {
  it('最初の画面を出す途中で例外が出たら、失敗の文を出し、例外はコンソールに残す', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => {});
    document.body.innerHTML = '<p id="status" class="visually-hidden"></p><div id="root"></div>';
    const broken = new Error('描画の失敗');
    window.mixsimStart = () => {
      throw broken;
    };
    createRoot(document.getElementById('root')!).render(createElement(LegacyScripts));
    await vi.waitFor(() => expect(document.getElementById('status')!.textContent).toBe('画面の読み込みに失敗しました。再読み込みしてください。'));
    expect(document.getElementById('status')!.className).toBe('panel');
    expect(logged).toHaveBeenCalledWith(broken);
  });
});
