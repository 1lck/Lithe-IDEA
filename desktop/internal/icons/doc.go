// Package icons holds the Lucide icons the Lithe desktop client draws, compiled into gfx.Icon
// values by scripts/desktop/generate-desktop-icons.sh, and the Viva mark the About page shows.
//
// icons.go and viva_mark.go are generated: do not edit them. To add or drop an icon, edit the
// ICONS list in the script and run it again. NOTICE carries the Lucide license text that
// icons.go reproduces in its header; viva_mark.go names its source and license in its own.
//
// agent_icons.go is generated too, from the SVG sources in agent/: the Agent conversation's own
// icons (AgentChevronDown, AgentSend, ...), drawn for Lithe's Agent UI with their own stroke
// widths and square line ends. To add one, put its SVG in agent/ and run the script again.
package icons
