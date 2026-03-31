package main

import "testing"

func TestIMin(t *testing.T) {
	tests := []struct {
		name string
		a, b int
		want int
	}{
		{"a less", 1, 5, 1},
		{"b less", 5, 1, 1},
		{"equal", 3, 3, 3},
		{"negative", -2, -5, -5},
		{"zero", 0, 0, 0},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := iMin(tt.a, tt.b); got != tt.want {
				t.Fatalf("iMin(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestIMax(t *testing.T) {
	tests := []struct {
		name string
		a, b int
		want int
	}{
		{"a greater", 5, 1, 5},
		{"b greater", 1, 5, 5},
		{"equal", 3, 3, 3},
		{"negative", -2, -5, -2},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := iMax(tt.a, tt.b); got != tt.want {
				t.Fatalf("iMax(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestSumBytes(t *testing.T) {
	lines := []logLine{
		{ByteLen: 10},
		{ByteLen: 20},
		{ByteLen: 5},
	}
	if got := sumBytes(lines); got != 35 {
		t.Fatalf("sumBytes = %d, want 35", got)
	}
	if got := sumBytes(nil); got != 0 {
		t.Fatalf("sumBytes(nil) = %d, want 0", got)
	}
}

func TestCleanLine(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"tabs", "a\tb", "a    b"},
		{"cr", "hello\r", "hello"},
		{"both", "a\tb\r", "a    b"},
		{"plain", "hello", "hello"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := cleanLine(tt.in); got != tt.want {
				t.Fatalf("cleanLine(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestClip(t *testing.T) {
	tests := []struct {
		name  string
		s     string
		width int
		want  string
	}{
		{"fits", "abc", 5, "abc"},
		{"exact", "abc", 3, "abc"},
		{"truncate", "abcdef", 4, "abc\u2026"},
		{"width_1", "abc", 1, "a"},
		{"width_0", "abc", 0, ""},
		{"empty", "", 5, ""},
		{"unicode", "\u00e4\u00f6\u00fc\u00df", 3, "\u00e4\u00f6\u2026"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := clip(tt.s, tt.width); got != tt.want {
				t.Fatalf("clip(%q, %d) = %q, want %q", tt.s, tt.width, got, tt.want)
			}
		})
	}
}

func TestFitLines(t *testing.T) {
	t.Run("pads_short", func(t *testing.T) {
		got := fitLines([]string{"a", "b"}, 10, 4)
		want := "a\nb\n\n"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("trims_long", func(t *testing.T) {
		got := fitLines([]string{"a", "b", "c", "d", "e"}, 10, 3)
		want := "a\nb\nc"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("zero_height", func(t *testing.T) {
		if got := fitLines([]string{"a"}, 10, 0); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})
}

func TestParseByteSize(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    int64
		wantErr bool
	}{
		// Raw integer bytes.
		{"raw_bytes", "16777216", 16777216, false},

		// IEC suffixes (powers of 1024).
		{"kib", "16KiB", 16384, false},
		{"mib", "16MiB", 16777216, false},
		{"gib", "1GiB", 1073741824, false},

		// SI suffixes (powers of 1000).
		{"kb", "16KB", 16000, false},
		{"mb", "16MB", 16000000, false},
		{"gb", "1GB", 1000000000, false},

		// Case insensitive.
		{"mib_lower", "16mib", 16777216, false},
		{"mib_upper", "16MIB", 16777216, false},
		{"gib_lower", "1gib", 1073741824, false},

		// Whitespace between number and suffix.
		{"space_mib", "16 MiB", 16777216, false},

		// Decimal with suffix.
		{"decimal_gib", "1.5GiB", 1610612736, false},

		// Error cases.
		{"zero", "0", 0, true},
		{"negative", "-1", 0, true},
		{"empty", "", 0, true},
		{"garbage", "garbage", 0, true},
		{"negative_suffix", "-5MiB", 0, true},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseByteSize(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseByteSize(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Fatalf("parseByteSize(%q) = %d, want %d", tt.input, got, tt.want)
			}
		})
	}
}
