// ログインのボタンの表示。メールの入力欄は、デモのメールが設定されている（emailLogin）ときだけ出る。ブラウザーの SDK は動かさない（画面の文字だけを見る）
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { LoginButton } from './LoginButton.tsx';

const config = { apiKey: 'AIzaTestKey', authDomain: 'mixsim-test-1.firebaseapp.com', projectId: 'mixsim-test-1' };

describe('LoginButton', () => {
  it('メールのログインが使えるなら、メールとパスワードの入力欄の下に Google のボタンを出す（クイックログインは無い）', () => {
    const html = renderToStaticMarkup(<LoginButton initialMessage={null} config={config} emailLogin />);
    expect(html).toContain('Google でログイン');
    expect(html).toContain('aria-label="メールアドレス"');
    expect(html).toContain('aria-label="パスワード"');
    expect(html).not.toContain('クイックログイン');
    // 並び: 入力欄 → Google
    expect(html.indexOf('aria-label="メールアドレス"')).toBeLessThan(html.indexOf('Google でログイン'));
  });

  it('メールのログインが使えなければ、Google のボタンだけを出す', () => {
    const html = renderToStaticMarkup(<LoginButton initialMessage={null} config={config} emailLogin={false} />);
    expect(html).toContain('Google でログイン');
    expect(html).not.toContain('クイックログイン');
    expect(html).not.toContain('メールアドレス'); // 入力欄も出さない（サーバーがメールのログインを通さないので）
  });
});
