package config

import "testing"

func TestWave5_IsFabricModeAlignment(t *testing.T) {
	c1 := &Config{}
	c1.Blockchain.Mode = ""
	c1.Blockchain.Fabric.Enabled = true
	if !c1.IsFabricMode() {
		t.Fatalf("expected IsFabricMode()=true when Mode is empty and Fabric.Enabled=true")
	}

	c2 := &Config{}
	c2.Blockchain.Mode = "mock"
	c2.Blockchain.Fabric.Enabled = true
	if c2.IsFabricMode() {
		t.Fatalf("expected IsFabricMode()=false when Mode is explicitly mock")
	}

	c3 := &Config{}
	c3.Blockchain.Mode = ""
	c3.Blockchain.Fabric.Mode = "fabric"
	if !c3.IsFabricMode() {
		t.Fatalf("expected IsFabricMode()=true when Fabric.Mode=fabric")
	}
}
