package protocol

import (
	"testing"
	"time"
)

func TestStage10MessagingContractsAndQuietHours(t *testing.T) {
	push := PushDeliveryContract()
	if err := push.Check(); err != nil {
		t.Fatalf("push.delivery/1 contract invalid: %v", err)
	}
	if push.ID() != PushDeliveryProtocol {
		t.Fatalf("unexpected push ID: %s", push.ID())
	}

	bridge := MessagingBridgeContract()
	if err := bridge.Check(); err != nil {
		t.Fatalf("messaging.bridge/1 contract invalid: %v", err)
	}
	if bridge.ID() != MessagingBridgeProtocol {
		t.Fatalf("unexpected bridge ID: %s", bridge.ID())
	}

	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	overnight := Reach{QuietFrom: "22:00", QuietTo: "08:00", Location: shanghai}
	if !overnight.InQuietHours(time.Date(2026, 12, 6, 23, 30, 0, 0, shanghai).UTC()) {
		t.Fatal("expected 23:30 local to be inside overnight quiet hours")
	}
	if !overnight.InQuietHours(time.Date(2026, 12, 7, 7, 15, 0, 0, shanghai).UTC()) {
		t.Fatal("expected 07:15 local to be inside overnight quiet hours")
	}
	if overnight.InQuietHours(time.Date(2026, 12, 7, 9, 0, 0, 0, shanghai).UTC()) {
		t.Fatal("expected 09:00 local to be outside overnight quiet hours")
	}

	daytime := Reach{QuietFrom: "12:00", QuietTo: "13:30", Location: shanghai}
	if !daytime.InQuietHours(time.Date(2026, 12, 6, 12, 45, 0, 0, shanghai).UTC()) {
		t.Fatal("expected 12:45 local to be inside daytime quiet hours")
	}
	if daytime.InQuietHours(time.Date(2026, 12, 6, 14, 0, 0, 0, shanghai).UTC()) {
		t.Fatal("expected 14:00 local to be outside daytime quiet hours")
	}

	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	prof := Profile{
		Member:      "alice",
		StatusText:  "In supplier review",
		StatusTone:  "warning",
		StatusUntil: now.Add(30 * time.Minute),
	}
	text, tone, _ := prof.ActiveStatus(now)
	if text != "In supplier review" || tone != "warning" {
		t.Fatalf("expected active status, got %q %q", text, tone)
	}
	expiredText, _, _ := prof.ActiveStatus(now.Add(31 * time.Minute))
	if expiredText != "" {
		t.Fatalf("expected expired status to clear automatically, got %q", expiredText)
	}
}
