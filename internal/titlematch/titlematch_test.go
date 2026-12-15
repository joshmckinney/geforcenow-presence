package titlematch

import "testing"

func TestBestMatch(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		candidates []string
		wantIdx    int
	}{
		{
			name:  "Roman numeral must reject unrelated word prefix match",
			query: "Starlight Odyssey IX",
			candidates: []string{
				"Starlight Odyssey: IXora – The Definitive Edition",
			},
			wantIdx: -1,
		},
		{
			name:  "Roman numeral IV accepts Arabic 4",
			query: "Starlight Odyssey IV",
			candidates: []string{
				"Starlight Odyssey: Ivory Tower",
				"Starlight Odyssey 4",
			},
			wantIdx: 1,
		},
		{
			name:  "Roman numeral V matches Enhanced edition and skips IV",
			query: "Starlight Odyssey V",
			candidates: []string{
				"Starlight Odyssey IV: The Complete Edition",
				"Starlight Odyssey V Enhanced",
			},
			wantIdx: 1,
		},
		{
			name:  "Roman numeral IV rejects V",
			query: "Starlight Odyssey IV",
			candidates: []string{
				"Starlight Odyssey V",
			},
			wantIdx: -1,
		},
		{
			name:  "Exact game preferred over DLC and soundtrack",
			query: "Neon Horizon 2099",
			candidates: []string{
				"Neon Horizon 2099: Glass Spire",
				"Neon Horizon 2099 Original Soundtrack",
				"Neon Horizon 2099",
			},
			wantIdx: 2,
		},
		{
			name:  "Arabic 3 matches Roman numeral III",
			query: "Ember's Gate 3",
			candidates: []string{
				"Ember's Gate: Enhanced Edition",
				"Ember's Gate III",
			},
			wantIdx: 1,
		},
		{
			name:  "Base sequel title matches subtitled candidate",
			query: "The Wanderer 3",
			candidates: []string{
				"The Wanderer 3: Frost Peak",
			},
			wantIdx: 0,
		},
		{
			name:  "Different subtitle rejects sibling title",
			query: "Void Knight: Survivor",
			candidates: []string{
				"Void Knight: Lost Order",
			},
			wantIdx: -1,
		},
		{
			name:  "Base title rejects sequel when base title is absent",
			query: "Riftway",
			candidates: []string{
				"Riftway 2",
			},
			wantIdx: -1,
		},
		{
			name:  "Soundtrack rejected when base game not present",
			query: "Cinder",
			candidates: []string{
				"Cinder Original Soundtrack",
			},
			wantIdx: -1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := BestMatch(tc.query, tc.candidates)
			if got != tc.wantIdx {
				t.Errorf("BestMatch(%q, %v) = %d, want %d", tc.query, tc.candidates, got, tc.wantIdx)
			}
		})
	}
}
