package version

import "testing"

func TestUpdateSizeBounds(t *testing.T) {
	for _, n := range []int64{1, 200 << 20, 218085713, maxAsset} {
		if err := checkAssetSize(n); err != nil {
			t.Errorf("%d: %v", n, err)
		}
	}
	for _, n := range []int64{0, maxAsset + 1} {
		if checkAssetSize(n) == nil {
			t.Errorf("accepted %d bytes", n)
		}
	}
}
