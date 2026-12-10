package version

// Version can be overridden at build time using:
// -ldflags "-X github.com/autobasix/autobasix-bridge/internal/version.Version=2.0.0"
var Version = "2.0.0"

// UpdatePublicKeyHex can be injected at build time to enforce Ed25519
// manifest verification on self-updates.
var UpdatePublicKeyHex = ""
