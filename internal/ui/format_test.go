package ui

import (
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
)

func TestHelpers(t *testing.T) {
	if got := ageString(105 * time.Second); got != "1m 45s" {
		t.Fatalf("ageString: %q", got)
	}
	if got := humanBytes(5_500_000_000); got != "5.1 GiB" {
		t.Fatalf("humanBytes: %q", got)
	}
}

func TestHumanBytes(t *testing.T) {
	for in, want := range map[int64]string{
		0: "0 B", 1: "1 B", 1023: "1023 B", 1024: "1.0 KiB", 1536: "1.5 KiB",
		1 << 20: "1.0 MiB", 3 << 30: "3.0 GiB", 1 << 40: "1.0 TiB", 1 << 50: "1.0 PiB", 1 << 60: "1.0 EiB",
	} {
		if got := humanBytes(in); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestAgeString(t *testing.T) {
	for in, want := range map[time.Duration]string{
		-5 * time.Second: "0s", 0: "0s", 59 * time.Second: "59s", 60 * time.Second: "1m 00s",
		61 * time.Second: "1m 01s", 59*time.Minute + 59*time.Second: "59m 59s", time.Hour: "1h 00m",
		25*time.Hour + 5*time.Minute: "1d 1h", 72 * time.Hour: "3d 0h", 1500 * time.Millisecond: "2s",
	} {
		if got := ageString(in); got != want {
			t.Errorf("ageString(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestShortKey(t *testing.T) {
	if got := shortKey("abcdefgh"); got != "abcdefgh" {
		t.Fatal(got)
	}
	if got := shortKey("abcdefghi"); got != "abcdefgh…" {
		t.Fatal(got)
	}
	if got := shortKey(""); got != "" {
		t.Fatal(got)
	}
}

func TestTruncate(t *testing.T) {
	for _, c := range []struct {
		in   string
		w    int
		want string
	}{
		{"hello", 10, "hello"}, {"hello", 5, "hello"}, {"hello", 4, "hel…"}, {"hello", 1, "…"},
		{"hello", 0, ""}, {"hello", -3, ""}, {"", 5, ""},
		{"日本語テキスト", 7, "日本語…"}, // wide characters count as two cells
	} {
		got := truncate(c.in, c.w)
		if got != c.want {
			t.Errorf("truncate(%q, %d) = %q, want %q", c.in, c.w, got, c.want)
		}
		if c.w > 0 && lipgloss.Width(got) > c.w {
			t.Errorf("truncate(%q, %d) is %d cells wide", c.in, c.w, lipgloss.Width(got))
		}
	}
}

func TestPad(t *testing.T) {
	for _, c := range []struct {
		in    string
		w     int
		right bool
		want  string
	}{
		{"ab", 5, false, "ab   "}, {"ab", 5, true, "   ab"}, {"abcdef", 4, false, "abc…"},
		{"abcdef", 4, true, "abc…"}, {"ab", 2, false, "ab"}, {"日本", 6, true, "  日本"},
	} {
		if got := pad(c.in, c.w, c.right); got != c.want {
			t.Errorf("pad(%q, %d, %v) = %q, want %q", c.in, c.w, c.right, got, c.want)
		}
	}
}

func TestOrDash(t *testing.T) {
	if orDash("") != "—" || orDash("x") != "x" {
		t.Fatal("orDash")
	}
}
