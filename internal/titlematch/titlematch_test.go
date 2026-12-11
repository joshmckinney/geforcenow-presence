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
				"Starlight Odyssey: IXion – The Definitive Edition",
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
			query: "Cyberpunk 2077",
			candidates: []string{
				"Cyberpunk 2077: Phantom Liberty",
				"Cyberpunk 2077 Original Soundtrack",
				"Cyberpunk 2077",
			},
			wantIdx: 2,
		},
		{
			name:  "Baldur's Gate 3 matches Roman numeral III",
			query: "Baldur's Gate 3",
			candidates: []string{
				"Baldur's Gate: Enhanced Edition",
				"Baldur's Gate III",
			},
			wantIdx: 1,
		},
		{
			name:  "The Witcher 3 matches Wild Hunt subtitle",
			query: "The Witcher 3",
			candidates: []string{
				"The Witcher 3: Wild Hunt",
			},
			wantIdx: 0,
		},
		{
			name:  "Star Wars Jedi Survivor rejects Fallen Order",
			query: "Star Wars Jedi: Survivor",
			candidates: []string{
				"Star Wars Jedi: Fallen Order",
			},
			wantIdx: -1,
		},
		{
			name:  "Portal rejects Portal 2 when Portal is absent",
			query: "Portal",
			candidates: []string{
				"Portal 2",
			},
			wantIdx: -1,
		},
		{
			name:  "Soundtrack rejected when base game not present",
			query: "Hades",
			candidates: []string{
				"Hades Original Soundtrack",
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
