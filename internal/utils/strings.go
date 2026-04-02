package utils

import "strings"

// TitleCase converts a string to title case (first letter of each word capitalized).
// Replaces deprecated strings.Title without adding an external dependency.
func TitleCase(s string) string {
	words := strings.Fields(s)
	for i, word := range words {
		if len(word) > 0 {
			words[i] = strings.ToUpper(word[:1]) + strings.ToLower(word[1:])
		}
	}
	return strings.Join(words, " ")
}
