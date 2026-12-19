package sms

import "testing"

func TestDeriveStatus(t *testing.T) {
	cases := []struct {
		name     string
		statuses []string
		want     string
	}{
		{"nil slice has no recipients and counts as failed", nil, "failed"},
		{"empty slice counts as failed", []string{}, "failed"},
		{"one pending", []string{"pending"}, "pending"},
		{"one sending and one sent", []string{"sending", "sent"}, "pending"},
		{"pending wins over failed even though none is sent", []string{"pending", "failed"}, "pending"},
		{"sending wins over sent and failed", []string{"sending", "sent", "failed"}, "pending"},
		{"all sent", []string{"sent", "sent"}, "sent"},
		{"all failed", []string{"failed", "failed"}, "failed"},
		{"one sent and one failed", []string{"sent", "failed"}, "partial"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := deriveStatus(tc.statuses)

			if got != tc.want {
				t.Errorf("deriveStatus(%v) = %q, want %q", tc.statuses, got, tc.want)
			}
		})
	}
}
