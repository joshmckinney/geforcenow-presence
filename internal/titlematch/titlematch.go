package titlematch

import (
	"strings"
	"unicode"
)

// romanToArabic maps standalone Roman numerals (2..16) to Arabic digits.
// Single "i" is handled separately so titles like "I Am Example" are not treated as "1".
var romanToArabic = map[string]string{
	"ii":   "2",
	"iii":  "3",
	"iv":   "4",
	"v":    "5",
	"vi":   "6",
	"vii":  "7",
	"viii": "8",
	"ix":   "9",
	"x":    "10",
	"xi":   "11",
	"xii":  "12",
	"xiii": "13",
	"xiv":  "14",
	"xv":   "15",
	"xvi":  "16",
}

var stopWords = map[string]bool{
	"the": true,
	"a":   true,
	"an":  true,
	"of":  true,
	"and": true,
}

var extraMediaTokens = map[string]bool{
	"soundtrack": true,
	"ost":        true,
	"artbook":    true,
	"demo":       true,
	"dlc":        true,
	"pack":       true,
	"bundle":     true,
	"upgrade":    true,
}

// BestMatch returns the index of the best-matching candidate title for query,
// or -1 if no candidate is an accurate match.
func BestMatch(query string, candidates []string) int {
	bestIdx := -1
	bestScore := 0.0

	for i, cand := range candidates {
		score, ok := Score(query, cand)
		if !ok {
			continue
		}
		if bestIdx == -1 || score > bestScore {
			bestIdx = i
			bestScore = score
		}
	}
	return bestIdx
}

// Score returns a [0, 1] similarity score and whether candidate is a valid match for query.
func Score(query, candidate string) (float64, bool) {
	qTokens := tokenize(query)
	cTokens := tokenize(candidate)
	if len(qTokens) == 0 || len(cTokens) == 0 {
		return 0, false
	}

	// Exact normalized token sequence match
	if strings.Join(qTokens, " ") == strings.Join(cTokens, " ") {
		return 1.0, true
	}

	qNums := extractSequelNumerals(qTokens)
	cNums := extractSequelNumerals(cTokens)

	// Every numeral token in the query must appear in the candidate.
	for num := range qNums {
		if !cNums[num] {
			return 0, false
		}
	}

	// Reject candidates that introduce a different non-year numeral token.
	for num := range cNums {
		if !qNums[num] && !isYearToken(num) {
			return 0, false
		}
	}

	qSet := significantSet(qTokens)
	cSet := significantSet(cTokens)
	if len(qSet) == 0 || len(cSet) == 0 {
		return 0, false
	}

	matched := 0
	for tok := range qSet {
		if cSet[tok] {
			matched++
		}
	}

	recall := float64(matched) / float64(len(qSet))
	precision := float64(matched) / float64(len(cSet))

	// Require strong query token coverage:
	// - Short titles (<= 4 significant tokens): every significant query token must match
	// - Longer titles: at least 80% of significant query tokens must match
	if len(qSet) <= 4 {
		if recall < 1.0 {
			return 0, false
		}
	} else if recall < 0.80 {
		return 0, false
	}

	// Reject candidates with too much unrelated extra text
	if precision < 0.40 {
		return 0, false
	}

	// F1-like harmonic mean weighted slightly toward recall
	f1 := (2 * precision * recall) / (precision + recall)

	// Penalize soundtracks / DLC / demos unless the query explicitly asked for them
	for tok := range cSet {
		if extraMediaTokens[tok] && !qSet[tok] {
			f1 -= 0.25
		}
	}

	if f1 < 0.50 {
		return 0, false
	}

	return f1, true
}

func tokenize(s string) []string {
	// Strip apostrophes inside words so "Ember's" == "Embers"
	cleaned := strings.NewReplacer("'", "", "’", "", "™", "", "®", "", "©", "").Replace(strings.ToLower(s))

	var raw []string
	var buf strings.Builder
	for _, r := range cleaned {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			buf.WriteRune(r)
		} else if buf.Len() > 0 {
			raw = append(raw, buf.String())
			buf.Reset()
		}
	}
	if buf.Len() > 0 {
		raw = append(raw, buf.String())
	}

	tokens := make([]string, 0, len(raw))
	for i, tok := range raw {
		if arabic, ok := romanToArabic[tok]; ok {
			tokens = append(tokens, arabic)
			continue
		}
		// Treat trailing standalone "i" as "1" (e.g. "Chronicle Quest I"), not leading "I Am Example"
		if tok == "i" && i > 0 && i == len(raw)-1 {
			tokens = append(tokens, "1")
			continue
		}
		tokens = append(tokens, tok)
	}
	return tokens
}

func significantSet(tokens []string) map[string]bool {
	out := make(map[string]bool, len(tokens))
	for _, tok := range tokens {
		if !stopWords[tok] {
			out[tok] = true
		}
	}
	// If all tokens were stopwords, keep them so matching still works
	if len(out) == 0 {
		for _, tok := range tokens {
			out[tok] = true
		}
	}
	return out
}

func extractSequelNumerals(tokens []string) map[string]bool {
	nums := make(map[string]bool)
	for _, tok := range tokens {
		if isAllDigits(tok) {
			nums[tok] = true
		}
	}
	return nums
}

func isAllDigits(s string) bool {
	if len(s) == 0 {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func isYearToken(s string) bool {
	return len(s) == 4 && (strings.HasPrefix(s, "19") || strings.HasPrefix(s, "20"))
}
