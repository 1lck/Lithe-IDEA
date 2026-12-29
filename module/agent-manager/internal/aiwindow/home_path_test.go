package aiwindow

import "testing"

func TestHomePathShortensBothPosixAndWindowsSeparators(t *testing.T) {
	cases := []struct {
		name string
		home string
		path string
		want string
	}{
		{
			name: "posix path under posix home",
			home: "/home/tester",
			path: "/home/tester/.alpha/config.toml",
			want: "~/.alpha/config.toml",
		},
		{
			name: "exact posix home",
			home: "/home/tester",
			path: "/home/tester",
			want: "~",
		},
		{
			name: "posix sibling prefix is not shortened",
			home: "/home/tester",
			path: "/home/tester2/.alpha/config.toml",
			want: "/home/tester2/.alpha/config.toml",
		},
		{
			name: "posix backslash sibling is not shortened",
			home: "/home/tester",
			path: `/home/tester\other`,
			want: `/home/tester\other`,
		},
		{
			name: "windows backslash path under windows home",
			home: `C:\Users\alice`,
			path: `C:\Users\alice\.alpha\config.toml`,
			want: `~\.alpha\config.toml`,
		},
		{
			name: "windows forward-slash path under windows home",
			home: `C:\Users\alice`,
			path: "C:/Users/alice/.alpha/config.toml",
			want: "~/.alpha/config.toml",
		},
		{
			name: "exact windows home with forward slashes",
			home: `C:\Users\alice`,
			path: "C:/Users/alice",
			want: "~",
		},
		{
			name: "windows sibling prefix is not shortened",
			home: `C:\Users\alice`,
			path: `C:\Users\alice2\.alpha\config.toml`,
			want: `C:\Users\alice2\.alpha\config.toml`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := &window{ctrl: &Controller{opts: WindowOptions{Home: tc.home}}}
			if got := w.homePath(tc.path); got != tc.want {
				t.Fatalf("homePath(%q) with home %q = %q, want %q", tc.path, tc.home, got, tc.want)
			}
		})
	}
}

func TestHomeTextShortensBothPosixAndWindowsSeparators(t *testing.T) {
	cases := []struct {
		name string
		home string
		text string
		want string
	}{
		{
			name: "posix command under posix home",
			home: "/home/tester",
			text: "files-mcp --root /home/tester/work --cwd /home/tester",
			want: "files-mcp --root ~/work --cwd ~",
		},
		{
			name: "windows backslash command under windows home",
			home: `C:\Users\alice`,
			text: `node C:\Users\alice\hooks\check.js --cwd C:\Users\alice`,
			want: `node ~\hooks\check.js --cwd ~`,
		},
		{
			name: "windows forward-slash command under windows home",
			home: `C:\Users\alice`,
			text: "node C:/Users/alice/hooks/check.js --cwd C:/Users/alice",
			want: "node ~/hooks/check.js --cwd ~",
		},
		{
			name: "windows mixed separators under windows home",
			home: `C:\Users\alice`,
			text: `node C:\Users\alice\hooks\check.js --root C:/Users/alice/work`,
			want: `node ~\hooks\check.js --root ~/work`,
		},
		{
			name: "sibling path in text is unchanged",
			home: `C:\Users\alice`,
			text: `node C:\Users\alice2\hooks\check.js`,
			want: `node C:\Users\alice2\hooks\check.js`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := &window{ctrl: &Controller{opts: WindowOptions{Home: tc.home}}}
			if got := w.homeText(tc.text); got != tc.want {
				t.Fatalf("homeText(%q) with home %q = %q, want %q", tc.text, tc.home, got, tc.want)
			}
		})
	}
}
