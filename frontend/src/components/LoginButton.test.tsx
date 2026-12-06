// ログインのボタンの表示。クイックログイン（デモ用）は、デモが設定されているときだけ出る。ブラウザーの SDK は動かさない（画面の文字だけを見る）
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { LoginButton } from './LoginButton.tsx';

const config = { apiKey: 'AIzaTestKey', authDomain: 'mixsim-test-1.firebaseapp.com', projectId: 'mixsim-test-1' };

describe('LoginButton', () => {
  it('デモが設定されていれば、Google のボタンの下にクイックログイン（デモ用）と説明を出す', () => {
    const html = renderToStaticMarkup(<LoginButton initialMessage={null} config={config} demo={{ email: 'demo@example.com', password: 'secret-1' }} />);
    expect(html).toContain('Google でログイン');
    expect(html).toContain('クイックログイン（デモ用）');
    expect(html).toContain('確認用の共有アカウントで入ります');
    expect(html.indexOf('Google でログイン')).toBeLessThan(html.indexOf('クイックログイン（デモ用）'));
  });

  it('デモが無ければ、クイックログインは出さない（Google のボタンだけ）', () => {
    const html = renderToStaticMarkup(<LoginButton initialMessage={null} config={config} demo={null} />);
    expect(html).toContain('Google でログイン');
    expect(html).not.toContain('クイックログイン');
  });

  it('メールとパスワードの値は、画面の文字（HTML）に出さない（ボタンを押したときだけ使う）', () => {
    const html = renderToStaticMarkup(<LoginButton initialMessage={null} config={config} demo={{ email: 'demo@example.com', password: 'secret-1' }} />);
    expect(html).not.toContain('secret-1');
    expect(html).not.toContain('demo@example.com');
  });
});
