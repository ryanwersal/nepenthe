package format

import "testing"

func TestBytes(t *testing.T) {
	tests := []struct {
		input int64
		want  string
	}{
		{0, "0 B"},
		{1, "1 B"},
		{1023, "1023 B"},
		{1024, "1 KB"},
		{1536, "1 KB"},
		{1024 * 1024, "1.0 MB"},
		{1024*1024 + 512*1024, "1.5 MB"},
		{1024 * 1024 * 1024, "1.0 GB"},
		{int64(1.5 * 1024 * 1024 * 1024), "1.5 GB"},
	}
	for _, tt := range tests {
		got := Bytes(tt.input)
		if got != tt.want {
			t.Errorf("Bytes(%d) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestCount(t *testing.T) {
	tests := []struct {
		input int64
		want  string
	}{
		{0, "0"},
		{1, "1"},
		{999, "999"},
		{1000, "1.0K"},
		{1500, "1.5K"},
		{999999, "1000.0K"},
		{1000000, "1.0M"},
		{2500000, "2.5M"},
	}
	for _, tt := range tests {
		got := Count(tt.input)
		if got != tt.want {
			t.Errorf("Count(%d) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestTerminalText(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{"目录/e\u0301/👩‍💻", "目录/e\u0301/👩‍💻"},
		{"a\x00\t\n\r\x1b\x7f\u009bb", "a�������b"},
		{"\u2028\u2029\u202e\u2066", "����"},
		{"a\xffb", "a�b"},
	} {
		if got := TerminalText(tt.input); got != tt.want {
			t.Errorf("TerminalText(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}
