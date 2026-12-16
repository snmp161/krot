package cli

import (
	"testing"
	"time"
)

// SPEC 4.3, 4.4, 6.14 T72: общее время listener — минуты по умолчанию,
// N/Nm/Nh, максимум 24 часа.
func TestListenDurationValues(t *testing.T) {
	cases := []struct {
		value string
		want  time.Duration
	}{
		{"", 15 * time.Minute},
		{"1", time.Minute},
		{"1m", time.Minute},
		{"1h", time.Hour},
		{"24", 24 * time.Minute},
		{"1440m", 24 * time.Hour},
		{"24h", 24 * time.Hour},
	}
	for _, tc := range cases {
		args := []string{"--udp-listener", "--port", "51820"}
		if tc.value != "" {
			args = append(args, "--listen-duration", tc.value)
		}
		cmd, err := Parse(args)
		if err != nil {
			t.Errorf("%q: %v", tc.value, err)
			continue
		}
		if cmd.ListenDuration != tc.want {
			t.Errorf("%q: duration = %v, want %v", tc.value, cmd.ListenDuration, tc.want)
		}
	}
}

// SPEC 4.3, 4.4 T72: нулевые, превышенные, дробные и чужие форматы отклоняются.
func TestListenDurationInvalidValues(t *testing.T) {
	for _, value := range []string{"0", "0m", "0h", "1441m", "25h", "1.5h", "30s", "1H", "abc", ""} {
		_, err := Parse([]string{"--udp-listener", "--port", "51820", "--listen-duration", value})
		if code := code(err); code != 3 {
			t.Errorf("%q: code = %d, want 3 (%v)", value, code, err)
		}
	}
	if _, err := Parse([]string{"--udp-checker", "--address", "127.0.0.1", "--port", "51820", "--listen-duration", "1m"}); code(err) != 2 {
		t.Fatalf("checker duration: code = %d, want 2 (%v)", code(err), err)
	}
}
