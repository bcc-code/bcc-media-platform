package graph

import "testing"

func TestAssetCursorRoundTrip(t *testing.T) {
	c := encodeAssetCursor(12345)
	id, err := decodeAssetCursor(c)
	if err != nil || id != 12345 {
		t.Fatalf("decode(%q) = %d, %v", c, id, err)
	}
	for _, bad := range []string{"12345", "!!", encodeAssetCursor(0)} {
		if _, err := decodeAssetCursor(bad); err == nil {
			t.Errorf("decode(%q) should fail", bad)
		}
	}
}
