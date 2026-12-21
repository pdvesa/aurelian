package sms

import "testing"

func TestDeriveStatus(t *testing.T) {
	cases := []struct {
		name     string
		statuses []string
		want     string
	}{
		{name: "nil slice has no recipients and counts as failed", statuses: nil, want: "failed"},
		{name: "empty slice counts as failed", statuses: []string{}, want: "failed"},
		{name: "one pending", statuses: []string{"pending"}, want: "pending"},
		{name: "one sending and one sent", statuses: []string{"sending", "sent"}, want: "pending"},
		{name: "pending wins over failed even though none is sent", statuses: []string{"pending", "failed"}, want: "pending"},
		{name: "sending wins over sent and failed", statuses: []string{"sending", "sent", "failed"}, want: "pending"},
		{name: "all sent", statuses: []string{"sent", "sent"}, want: "sent"},
		{name: "all failed", statuses: []string{"failed", "failed"}, want: "failed"},
		{name: "one sent and one failed", statuses: []string{"sent", "failed"}, want: "partial"},
		{name: "an unknown status counts as not sent", statuses: []string{"sent", "delivered"}, want: "partial"},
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
