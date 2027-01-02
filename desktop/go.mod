module github.com/1lck/Lithe-IDEA/desktop

go 1.27

// gofmt output differs between releases (1.27 aligns long map keys differently),
// so CI (setup-go reads this line) and local builds must format with one toolchain.
toolchain go1.27.5

require (
	github.com/creack/pty v1.1.24
	github.com/ebitengine/purego v0.11.3
	github.com/ekesti/limn v0.9.0
	github.com/tailscale/hujson v0.0.0-20261214173757-8cf2fc3ee7af
	github.com/ulikunitz/xz v0.5.18
	github.com/vivaui/viva v0.7.5-0.20261231103852-7b79a3e19876
	github.com/zalando/go-keyring v0.2.9
	golang.org/x/sys v0.51.0
)

require (
	github.com/Microsoft/go-winio v0.6.4 // indirect
	github.com/danieljoos/wincred v1.2.3 // indirect
	github.com/godbus/dbus/v5 v5.2.4 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
)

replace github.com/vivaui/viva => github.com/Lithe-IDEA/viva v0.7.2-0.20270102061916-9da0c783fe7f
