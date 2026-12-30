package gobag

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// StructCell describes a struct field intended for tabular display.
// String lengths are measured in Unicode code points.
type StructCell struct {
	Name      string
	NameLen   int
	Value     string
	ValueLen  int
	NameAlign rune
	Align     rune
	Order     int
}

// String returns a human-readable representation of the cell for debugging.
func (s *StructCell) String() string {
	return fmt.Sprintf("%s(%d)=%s(%d) align %c, order %d", s.Name, s.NameLen, s.Value, s.ValueLen, s.Align, s.Order)
}

// Compare compares two cells by display order, then by column name.
func (s *StructCell) Compare(other *StructCell) int {
	if n := cmp.Compare(s.Order, other.Order); n != 0 {
		return n
	}
	return cmp.Compare(s.Name, other.Name)
}

// CellInfo extracts column metadata and formatted field values from a
// struct or a pointer to a struct. Fields with missing or empty "cell"
// tags are ignored.
//
// A cell tag consists of a column header followed by optional
// comma-separated options, which may appear in any order.
//
// Supported options include:
//
//   - l, c, r: left, center, or right alignment of field values.
//   - nl, nc, nr: left, center, or right alignment of column headers.
//   - An integer specifying the column display order.
//
// If multiple options of the same kind are specified, the last one
// takes precedence.
//
// Examples:
//
//	ID      int    `cell:"ID,r,nc,1"`
//	Name    string `cell:"Name,2,l"`
//	Address string `cell:"Address"`
//	Active  bool   `cell:"Active,c,nl"`
//
// Values are left-aligned by default. Column headers inherit the value
// alignment unless explicitly overridden. The default display order is
// the zero-based position among included fields.
//
// Cells are returned in struct declaration order, regardless of their
// specified display order.
//
// Field values are formatted using [fmt.Sprint]. Lengths are measured
// in Unicode code points and may differ from terminal display widths.
//
// CellInfo returns an error if s is neither a struct nor a non-nil
// pointer to a struct, or if a cell tag contains an invalid option.
func CellInfo(s any) ([]*StructCell, error) {
	v := reflect.Indirect(reflect.ValueOf(s))
	if v.Kind() != reflect.Struct {
		return nil, fmt.Errorf("expected struct")
	}
	t := v.Type()

	list := make([]*StructCell, 0, t.NumField())

	for i := range t.NumField() {
		tag, ok := t.Field(i).Tag.Lookup("cell")
		if !ok || tag == "" {
			continue
		}

		elements := strings.Split(tag, ",")

		value := fmt.Sprint(v.Field(i))
		c := &StructCell{
			Name:     elements[0],
			NameLen:  utf8.RuneCountInString(elements[0]),
			Value:    value,
			ValueLen: utf8.RuneCountInString(value),
			Align:    'l',
			Order:    len(list),
		}

		for _, opt := range elements[1:] {
			if opt == "l" || opt == "c" || opt == "r" {
				c.Align = rune(opt[0])
			} else if opt == "nl" || opt == "nc" || opt == "nr" {
				c.NameAlign = rune(opt[1])
			} else {
				o, err := strconv.Atoi(opt)
				if err != nil {
					return nil, fmt.Errorf("bad cell option: %s", opt)
				}
				c.Order = o
			}
		}

		if c.NameAlign == 0 {
			c.NameAlign = c.Align
		}

		list = append(list, c)
	}

	return list, nil
}

// Table formats a slice or array of structs or struct pointers as a
// plain-text table without column headers.
//
// Columns are selected and formatted according to the "cell" tags
// documented by [CellInfo]. All rows must share the same column layout.
//
// Columns are sorted by display order and then by column name.
// Columns with identical sort keys retain their declaration order.
//
// Adjacent columns are separated by a single space, and each row
// ends with a newline.
//
// Table returns an empty string if there are no rows or columns.
func Table(s any) (string, error) {
	return table(s, false, 0)
}

// TableWithHeader formats a table as described by [Table], including
// a header row containing the column names.
//
// Column widths accommodate both the headers and the formatted values.
func TableWithHeader(s any) (string, error) {
	return table(s, true, 0)
}

// TableWithHeaderAndBar formats a table as described by [TableWithHeader],
// adding a horizontal separator between the header and the data rows.
//
// The separator consists of the specified rune repeated across the
// width of the table. A zero rune disables the separator.}
func TableWithHeaderAndBar(s any, bar rune) (string, error) {
	return table(s, true, bar)
}

// table formats tabular data with an optional header and separator.
//
// Column widths and cell values are stored in declaration order.
// A separate index slice maps display positions to cell positions,
// allowing all rows to share a single sorted column order.
func table(s any, header bool, bar rune) (string, error) {
	v := reflect.Indirect(reflect.ValueOf(s))
	if v.Kind() != reflect.Slice && v.Kind() != reflect.Array {
		return "", fmt.Errorf("expected slice or array of structs")
	}

	if v.Len() == 0 {
		return "", nil
	}

	var pads []int
	var index []int
	rows := make([][]*StructCell, v.Len())

	for i := range v.Len() {
		cells, err := CellInfo(v.Index(i).Interface())
		if err != nil {
			return "", fmt.Errorf("row %d: %w", i, err)
		}

		rows[i] = cells

		if i == 0 {
			// Initialize column widths and display order.
			pads = make([]int, len(cells))
			index = make([]int, len(cells))

			for j, cell := range cells {
				if header {
					pads[j] = cell.NameLen
				}
				index[j] = j
			}

			// Sort column indices once, preserving the original cell order.
			slices.SortStableFunc(index, func(a, b int) int {
				return cells[a].Compare(cells[b])
			})
		} else if len(cells) != len(index) {
			return "", fmt.Errorf("row %d: expected %d columns, got %d",
				i, len(index), len(cells))
		}

		// Calculate maximum column widths.
		for j, cell := range cells {
			pads[j] = max(pads[j], cell.ValueLen)
		}
	}

	if len(index) == 0 {
		return "", nil
	}

	var sb strings.Builder

	if header {
		// Write column headers in display order.
		barLen := len(index) - 1

		for j, k := range index {
			if j > 0 {
				sb.WriteByte(' ')
			}

			sb.WriteString(rows[0][k].PadName(pads[k]))
			barLen += pads[k]
		}
		sb.WriteByte('\n')

		// Write optional header separator.
		if bar != 0 {
			sb.WriteString(strings.Repeat(string(bar), barLen))
			sb.WriteByte('\n')
		}
	}

	// Write data rows in display order.
	for _, row := range rows {
		for j, k := range index {
			if j > 0 {
				sb.WriteByte(' ')
			}

			sb.WriteString(row[k].PadValue(pads[k]))
		}
		sb.WriteByte('\n')
	}

	return sb.String(), nil
}

// pad pads text with spaces to the specified width using its previously
// calculated length.
//
// Alignment is left for 'l', right for 'r', and centered otherwise.
// When centering requires an odd number of spaces, the extra space
// is placed on the right.
//
// Text is never truncated.
func pad(text string, length, width int, align rune) string {
	if length >= width {
		return text
	}

	diff := width - length
	left := diff / 2

	switch align {
	case 'l':
		left = 0
	case 'r':
		left = diff
	}

	return strings.Repeat(" ", left) + text + strings.Repeat(" ", diff-left)
}

// PadName returns the column header padded with spaces to the specified
// width according to NameAlign. The header is never truncated.
func (s *StructCell) PadName(width int) string {
	return pad(s.Name, s.NameLen, width, s.NameAlign)
}

// PadValue returns the formatted field value padded with spaces to the
// specified width according to Align. The value is never truncated.
func (s *StructCell) PadValue(width int) string {
	return pad(s.Value, s.ValueLen, width, s.Align)
}
