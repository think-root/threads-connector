package threads

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSplitTextCountsCharactersNotBytes(t *testing.T) {
	text := strings.TrimSpace(strings.Repeat("слово ", 83)) // 497 characters, 912 bytes
	if chunks := splitText(text, maxCharLimit); len(chunks) != 1 || chunks[0] != text {
		t.Errorf("got %d chunks, want the text in one", len(chunks))
	}
}

func TestTextLengthCountsEmojiAsBytes(t *testing.T) {
	for text, want := range map[string]int{"Привіт, світе!": 14, "🎉": 4, "ok 🎉": 7, "1 + 1 = 2 €": 11, "‼️": 6, "ℹ️": 6, "↔️": 6, "👨‍💻": 11} {
		if got := textLength(text); got != want {
			t.Errorf("textLength(%q) = %d, want %d", text, got, want)
		}
	}
}

func TestSplitTextChunksFitAndKeepTheText(t *testing.T) {
	for name, word := range map[string]string{"english": "word ", "ukrainian": "слово ", "emoji": "🎉🎉 ", "no spaces": "ї"} {
		t.Run(name, func(t *testing.T) {
			for n := maxCharLimit - 5; n <= 2600; n += 3 {
				text := string([]rune(strings.Repeat(word, n))[:n])
				chunks := splitText(text, maxCharLimit)
				for i, chunk := range chunks {
					if chunk == "" || !utf8.ValidString(chunk) || textLength(chunk) > maxCharLimit {
						t.Fatalf("text of %d characters: chunk %d has length %d", n, i, textLength(chunk))
					}
				}
				if strings.Join(strings.Fields(strings.Join(chunks, "")), "") != strings.Join(strings.Fields(text), "") {
					t.Fatalf("text of %d characters: the chunks do not add up to the text", n)
				}
			}
		})
	}
}
