// ログインのボタンの表示。クイックログイン（デモ用）は、デモが設定されているときだけ出る。ブラウザーの SDK は動かさない（画面の文字だけを見る）
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { LoginButton } from './LoginButton.tsx';

const config = { apiKey: 'AIzaTestKey', authDomain: 'mixsim-test-1.firebaseapp.com', projectId: 'mixsim-test-1' };

describe('LoginButton', () => {
  it('デモが設定されていれば、Google のボタンの下にクイックログイン（デモ用）を出す', () => {
    const html = renderToStaticMarkup(<LoginButton initialMessage={null} config={config} demo={{ email: 'demo@example.com', password: 'secret-1' }} />);
    expect(html).toContain('Google でログイン');
    expect(html).toContain('クイックログイン（デモ用）');
    expect(html).toContain('aria-label="メールアドレス"');
    expect(html).toContain('aria-label="パスワード"');
    // 並び: 入力欄 → Google → クイックログイン
    expect(html.indexOf('aria-label="メールアドレス"')).toBeLessThan(html.indexOf('Google でログイン'));
    expect(html.indexOf('Google でログイン')).toBeLessThan(html.indexOf('クイックログイン（デモ用）'));
  });

  it('デモが無ければ、クイックログインは出さない（Google のボタンだけ）', () => {
    const html = renderToStaticMarkup(<LoginButton initialMessage={null} config={config} demo={null} />);
    expect(html).toContain('Google でログイン');
    expect(html).not.toContain('クイックログイン');
    expect(html).not.toContain('メールアドレス'); // 入力欄も出さない（サーバーがメールのログインを通さないので）
  });

  it('メールとパスワードの値は、画面の文字（HTML）に出さない（ボタンを押したときだけ使う）', () => {
    const html = renderToStaticMarkup(<LoginButton initialMessage={null} config={config} demo={{ email: 'demo@example.com', password: 'secret-1' }} />);
    expect(html).not.toContain('secret-1');
    expect(html).not.toContain('demo@example.com');
  });
});
