package server

import (
	"testing"
	"time"
)

func TestClaimCloudStatusHonorsCooldownAndForce(t *testing.T) {
	server := &Server{
		cfg:             Config{CloudMQTTStatusCooldown: time.Minute},
		cloudStatusNext: map[string]time.Time{},
	}
	if !server.claimCloudStatus("01PTEST", false) {
		t.Fatal("first cloud status request should be allowed")
	}
	if server.claimCloudStatus("01PTEST", false) {
		t.Fatal("cloud status request should be throttled during cooldown")
	}
	if !server.claimCloudStatus("01PTEST", true) {
		t.Fatal("forced cloud status request should bypass cooldown")
	}
}
