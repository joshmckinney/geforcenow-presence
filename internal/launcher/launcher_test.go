package launcher

import "testing"

func TestMatchesDiscordProcess(t *testing.T) {
	tests := []struct {
		name    string
		rawCmd  string
		wantHit bool
	}{
		{
			name:    "native official Discord",
			rawCmd:  "/usr/share/discord/Discord\x00--enable-crashpad\x00",
			wantHit: true,
		},
		{
			name:    "native Vesktop RPM",
			rawCmd:  "/opt/Vesktop/vesktop\x00--ozone-platform-hint=auto\x00",
			wantHit: true,
		},
		{
			name:    "Vesktop Flatpak space-joined argv0 (real Chromium/Electron rewrite)",
			rawCmd:  "/app/bin/vesktop/vesktop.bin --enable-speech-dispatcher\x00",
			wantHit: true,
		},
		{
			name:    "Vesktop Flatpak space-joined zygote helper ignored",
			rawCmd:  "/app/bin/vesktop/vesktop.bin --type=zygote --no-zygote-sandbox\x00",
			wantHit: false,
		},
		{
			name:    "native Equibop",
			rawCmd:  "/usr/bin/equibop\x00",
			wantHit: true,
		},
		{
			name:    "electron wrapper running vesktop",
			rawCmd:  "/usr/bin/electron32\x00/usr/lib/vesktop/app.asar\x00",
			wantHit: true,
		},
		{
			name:    "Vesktop Flatpak bwrap",
			rawCmd:  "/usr/bin/bwrap\x00--args\x0042\x00dev.vencord.Vesktop\x00",
			wantHit: true,
		},
		{
			name:    "Discord Flatpak wrapper",
			rawCmd:  "/usr/bin/flatpak\x00run\x00com.discordapp.Discord\x00",
			wantHit: true,
		},
		{
			name:    "Equibop Flatpak bwrap",
			rawCmd:  "/usr/bin/bwrap\x00--ro-bind\x00io.github.equicord.equibop\x00",
			wantHit: true,
		},
		{
			name:    "Vesktop renderer helper ignored",
			rawCmd:  "/opt/Vesktop/vesktop\x00--type=renderer\x00--enable-crashpad\x00",
			wantHit: false,
		},
		{
			name:    "Discord GPU helper ignored",
			rawCmd:  "/usr/share/discord/Discord\x00--type=gpu-process\x00",
			wantHit: false,
		},
		{
			name:    "editor editing vesktop file ignored",
			rawCmd:  "/usr/bin/vim\x00vesktop_notes.md\x00",
			wantHit: false,
		},
		{
			name:    "git clone of vesktop fork ignored",
			rawCmd:  "/usr/bin/git\x00clone\x00https://github.com/sdrcgh/geforcenow-presence-vesktop\x00",
			wantHit: false,
		},
		{
			name:    "self process ignored",
			rawCmd:  "/home/josh/.local/bin/geforcenow-presence\x00--interval\x005\x00",
			wantHit: false,
		},
		{
			name:    "dummy launcher process ignored",
			rawCmd:  "/tmp/geforcenow-presence-dummies/discord.exe\x00",
			wantHit: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			exeBase, cmdlineStr, isHelper, ok := parseProcCmdline([]byte(tc.rawCmd))
			if !ok {
				t.Fatalf("parseProcCmdline failed for %q", tc.rawCmd)
			}
			got := matchesDiscordProcess(exeBase, cmdlineStr, isHelper)
			if got != tc.wantHit {
				t.Errorf("matchesDiscordProcess(%q, %q, %v) = %v, want %v", exeBase, cmdlineStr, isHelper, got, tc.wantHit)
			}
		})
	}
}

func TestOrderedDiscordClients(t *testing.T) {
	def := orderedDiscordClients("")
	if len(def) < 3 || def[0].id != "vesktop" {
		t.Fatalf("expected default order starting with vesktop, got %+v", def)
	}

	prefDiscord := orderedDiscordClients("discord")
	if len(prefDiscord) != len(def) || prefDiscord[0].id != "discord" {
		t.Fatalf("expected discord first when preferred, got %+v", prefDiscord)
	}

	prefEquibop := orderedDiscordClients("equibop")
	if len(prefEquibop) != len(def) || prefEquibop[0].id != "equibop" {
		t.Fatalf("expected equibop first when preferred, got %+v", prefEquibop)
	}
}

func TestSplitCommandArgs(t *testing.T) {
	got := splitCommandArgs(`google-chrome --app="https://play.geforcenow.com" --profile-directory='Gaming Profile'`)
	want := []string{"google-chrome", "--app=https://play.geforcenow.com", "--profile-directory=Gaming Profile"}
	if len(got) != len(want) {
		t.Fatalf("splitCommandArgs() = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("arg[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}
