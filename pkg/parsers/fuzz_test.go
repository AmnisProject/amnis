// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package parsers

import "testing"

// FuzzParse explores edge cases in automatic format detection, zlib decompression, and AWG 3.1 validation.
func FuzzParse(f *testing.F) {
	f.Add("[Interface]\nPrivateKey = " + testPrivKey + "\nHeaderProtectionKey = " + testHPK +
		"\n[Peer]\nPublicKey = " + testPubKey + "\nEndpoint = 203.0.113.1:51820\n")
	f.Add("vpn://eJyrVkrOzytJzMwrLlayUorWUUosS81RslKK1oGKAgC4EwlA")
	f.Add("[Interface]\nH1 = 10-20-30\n[Peer]\nEndpoint = :0\n")

	f.Fuzz(func(_ *testing.T, input string) {
		_, _ = Parse(input, nil)
	})
}
