package codex

import "testing"

func TestModelListIncludesGPTImage2(t *testing.T) {
	t.Parallel()
	for _, model := range ModelList {
		if model == "gpt-image-2" {
			return
		}
	}
	t.Fatalf("ModelList does not include gpt-image-2: %#v", ModelList)
}
