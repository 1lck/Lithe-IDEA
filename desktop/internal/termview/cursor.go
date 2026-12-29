package termview

// Cursor preferences are host data, not a dependency on a screen model.
type CursorStyle uint8

const (
	CursorBlock CursorStyle = iota
	CursorBar
	CursorUnderline
)

type CursorThickness uint8

const (
	CursorNormal CursorThickness = iota
	CursorThin
	CursorThick
)

type Cursor struct {
	Shape     CursorStyle
	Thickness CursorThickness
}

func (v *View) SetCursor(c Cursor) { v.cursor = c }

func (v *View) Cursor() Cursor { return v.cursor }
