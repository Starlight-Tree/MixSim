package main

// チャットの環境変数（chat_config.go）。キーの値は、ログにも誤りにも出さない。

import (
	"strings"
	"testing"
)

func envOf(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestChatConfigProvider(t *testing.T) {
	const key = "AIzaSy-FAKE-KEY_0123456789abcdefghijk"
	cases := []struct {
		name      string
		env       map[string]string
		ready     bool
		logPart   string // ログに出る理由の一部（空なら見ない）
		wantModel string
	}{
		{"何も設定しない", map[string]string{}, false, "未設定", ""},
		{"提供元だけ（キーがない）", map[string]string{"CHAT_PROVIDER": "gemini_api"}, false, "GEMINI_API_KEY が空", ""},
		{"キーに空白", map[string]string{"CHAT_PROVIDER": "gemini_api", "GEMINI_API_KEY": "AIza abc"}, false, "使えない文字", ""},
		{"キーの末尾に改行", map[string]string{"CHAT_PROVIDER": "gemini_api", "GEMINI_API_KEY": key + "\n"}, false, "使えない文字", ""},
		{"キーに全角", map[string]string{"CHAT_PROVIDER": "gemini_api", "GEMINI_API_KEY": "ＡＩｚａ" + key}, false, "使えない文字", ""},
		{"知らない提供元", map[string]string{"CHAT_PROVIDER": "agent_platform", "GEMINI_API_KEY": key}, false, "正しくありません", ""},
		{"-latest の別名", map[string]string{"CHAT_PROVIDER": "gemini_api", "GEMINI_API_KEY": key, "GEMINI_MODEL": "gemini-flash-latest"}, false, "-latest", ""},
		{"形が違うモデル", map[string]string{"CHAT_PROVIDER": "gemini_api", "GEMINI_API_KEY": key, "GEMINI_MODEL": "models/x"}, false, "GEMINI_MODEL", ""},
		{"キーがあっても、提供元が空なら使わない", map[string]string{"GEMINI_API_KEY": key}, false, "未設定", ""},
		{"既定のモデル", map[string]string{"CHAT_PROVIDER": "gemini_api", "GEMINI_API_KEY": key}, true, "", defaultGeminiModel},
		{"モデルを指定", map[string]string{"CHAT_PROVIDER": "gemini_api", "GEMINI_API_KEY": key, "GEMINI_MODEL": "gemini-3.8-flash"}, true, "", "gemini-3.8-flash"},
		{"モデルが空白だけ（既定）", map[string]string{"CHAT_PROVIDER": "gemini_api", "GEMINI_API_KEY": key, "GEMINI_MODEL": "  "}, true, "", defaultGeminiModel},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs := &logBuffer{}
			service, err := newChatFromEnv(envOf(tc.env), newMemoryUsage(), logs.logf)
			if err != nil {
				t.Fatalf("起動を止める誤りではありません: %v", err)
			}
			if service.ready() != tc.ready {
				t.Fatalf("ready = %v、期待 %v。ログ: %s", service.ready(), tc.ready, logs.text())
			}
			text := logs.text()
			if tc.logPart != "" && !strings.Contains(text, tc.logPart) {
				t.Errorf("ログに %q がありません: %s", tc.logPart, text)
			}
			if tc.wantModel != "" {
				if g, ok := service.interpreter.(*geminiInterpreter); !ok || g.model != tc.wantModel || !strings.Contains(text, tc.wantModel) {
					t.Errorf("モデル: %v、ログ: %s", service.interpreter, text)
				}
			}
			// キーの値は、どの場合も、ログに出ない（形が不正なキーの一部も）
			for _, value := range tc.env {
				if strings.HasPrefix(value, "AIza") || strings.Contains(value, "FAKE-KEY") {
					if strings.Contains(text, strings.TrimSpace(value)) || strings.Contains(text, "FAKE-KEY") {
						t.Errorf("キーの値がログに出ています: %s", text)
					}
				}
			}
		})
	}
}

func TestChatConfigAnthropicProvider(t *testing.T) {
	const key = "sk-ant-api03-FAKE-KEY_0123456789abcdefghijk"
	cases := []struct {
		name      string
		env       map[string]string
		ready     bool
		logPart   string // ログに出る理由の一部（空なら見ない）
		wantModel string
	}{
		{"提供元だけ（キーがない）", map[string]string{"CHAT_PROVIDER": "anthropic"}, false, "ANTHROPIC_API_KEY が空", ""},
		{"キーに空白", map[string]string{"CHAT_PROVIDER": "anthropic", "ANTHROPIC_API_KEY": "sk-ant abc"}, false, "使えない文字", ""},
		{"キーの末尾に改行", map[string]string{"CHAT_PROVIDER": "anthropic", "ANTHROPIC_API_KEY": key + "\n"}, false, "使えない文字", ""},
		{"キーに全角", map[string]string{"CHAT_PROVIDER": "anthropic", "ANTHROPIC_API_KEY": "ｓｋ" + key}, false, "使えない文字", ""},
		{"Gemini のキーだけ（Claude のキーがない）", map[string]string{"CHAT_PROVIDER": "anthropic", "GEMINI_API_KEY": "AIzaSy-FAKE"}, false, "ANTHROPIC_API_KEY が空", ""},
		{"-latest の別名", map[string]string{"CHAT_PROVIDER": "anthropic", "ANTHROPIC_API_KEY": key, "ANTHROPIC_MODEL": "claude-haiku-latest"}, false, "-latest", ""},
		{"形が違うモデル", map[string]string{"CHAT_PROVIDER": "anthropic", "ANTHROPIC_API_KEY": key, "ANTHROPIC_MODEL": "models/x"}, false, "ANTHROPIC_MODEL", ""},
		{"キーがあっても、提供元が空なら使わない", map[string]string{"ANTHROPIC_API_KEY": key}, false, "未設定", ""},
		{"既定のモデル", map[string]string{"CHAT_PROVIDER": "anthropic", "ANTHROPIC_API_KEY": key}, true, "", defaultAnthropicModel},
		{"モデルを指定", map[string]string{"CHAT_PROVIDER": "anthropic", "ANTHROPIC_API_KEY": key, "ANTHROPIC_MODEL": "claude-sonnet-5-5"}, true, "", "claude-sonnet-5-5"},
		{"モデルが空白だけ（既定）", map[string]string{"CHAT_PROVIDER": "anthropic", "ANTHROPIC_API_KEY": key, "ANTHROPIC_MODEL": "  "}, true, "", defaultAnthropicModel},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs := &logBuffer{}
			service, err := newChatFromEnv(envOf(tc.env), newMemoryUsage(), logs.logf)
			if err != nil {
				t.Fatalf("起動を止める誤りではありません: %v", err)
			}
			if service.ready() != tc.ready {
				t.Fatalf("ready = %v、期待 %v。ログ: %s", service.ready(), tc.ready, logs.text())
			}
			text := logs.text()
			if tc.logPart != "" && !strings.Contains(text, tc.logPart) {
				t.Errorf("ログに %q がありません: %s", tc.logPart, text)
			}
			if tc.wantModel != "" {
				if a, ok := service.interpreter.(*anthropicInterpreter); !ok || a.model != tc.wantModel || !strings.Contains(text, tc.wantModel) {
					t.Errorf("モデル: %v、ログ: %s", service.interpreter, text)
				}
			}
			// キーの値は、どの場合も、ログに出ない（形が不正なキーの一部も）
			for _, value := range tc.env {
				if strings.HasPrefix(value, "sk-ant") || strings.Contains(value, "FAKE-KEY") {
					if strings.Contains(text, strings.TrimSpace(value)) || strings.Contains(text, "FAKE-KEY") {
						t.Errorf("キーの値がログに出ています: %s", text)
					}
				}
			}
		})
	}
}

func TestChatConfigLimits(t *testing.T) {
	service, err := newChatFromEnv(envOf(nil), newMemoryUsage(), t.Logf)
	if err != nil || service.userLimit != 50 || service.allLimit != 300 || service.maxOutputTokens != 1024 {
		t.Fatalf("既定: %+v %v", service, err)
	}
	service, err = newChatFromEnv(envOf(map[string]string{"CHAT_DAILY_LIMIT_USER": "5", "CHAT_DAILY_LIMIT_ALL": " 50 ", "CHAT_MAX_OUTPUT_TOKENS": "2048"}), newMemoryUsage(), t.Logf)
	if err != nil || service.userLimit != 5 || service.allLimit != 50 || service.maxOutputTokens != 2048 {
		t.Fatalf("指定: %+v %v", service, err)
	}
	service, err = newChatFromEnv(envOf(map[string]string{"CHAT_DAILY_LIMIT_USER": "0"}), newMemoryUsage(), t.Logf)
	if err != nil || service.userLimit != 0 {
		t.Fatalf("0 は、全員が断られる値として通す: %+v %v", service, err)
	}
	for name, env := range map[string]map[string]string{
		"本人の上限が負":     {"CHAT_DAILY_LIMIT_USER": "-1"},
		"全体の上限が文字":    {"CHAT_DAILY_LIMIT_ALL": "many"},
		"上限が大きすぎる":    {"CHAT_DAILY_LIMIT_ALL": "100001"},
		"出力の上限が小さすぎる": {"CHAT_MAX_OUTPUT_TOKENS": "10"},
		"出力の上限が大きすぎる": {"CHAT_MAX_OUTPUT_TOKENS": "100000"},
		"出力の上限が文字":    {"CHAT_MAX_OUTPUT_TOKENS": "x"},
	} {
		if _, err := newChatFromEnv(envOf(env), newMemoryUsage(), t.Logf); err == nil {
			t.Errorf("%s: 通りました", name)
		}
	}
}
