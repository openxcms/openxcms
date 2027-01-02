package oidc

import "testing"

func TestProviderMetadata(t *testing.T) {
	p := &Provider{meta: Metadata{Issuer: "https://id.example/ü"}}
	if p.Metadata().Issuer != "https://id.example/ü" {
		t.Error(p.Metadata())
	}
}
