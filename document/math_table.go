package document

import (
	"strconv"
	"strings"
)

func hasExplicitBorderSpacing(n *node) bool {
	for p := n; p != nil; p = p.parent {
		if p.decl != nil {
			if _, ok := p.decl["border-spacing"]; ok {
				return true
			}
		}
		if !p.mathNS && p.tag == "table" && strings.TrimSpace(p.attrs["cellspacing"]) != "" {
			return true
		}
	}
	return false
}

// parseMathSpanAttr implements HTML table colspan/rowspan non-negative integer parsing
// as referenced by MathML Core §3.5.3 (with "columnspan" in place of "colspan").
func parseMathSpanAttr(raw string, isRowSpan bool) int {
	s := trimASCIIWhitespace(raw)
	if s == "" {
		return 1
	}
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 1
	}
	v, err := strconv.Atoi(s[:end])
	if err != nil {
		if isRowSpan {
			return 65534
		}
		return 1000
	}
	if isRowSpan {
		if v > 65534 {
			return 65534
		}
		return v
	}
	if v == 0 {
		return 1
	}
	if v > 1000 {
		return 1000
	}
	return v
}

func mathAnonMrowStyle(s style) style {
	return style{
		display:          "block math",
		direction:        s.direction,
		mathStyle:        s.mathStyle,
		mathShift:        s.mathShift,
		mathDepth:        s.mathDepth,
		mathFontSize:     s.mathFontSize,
		inMath:           s.inMath,
		size:             s.size,
		rootSize:         s.rootSize,
		line:             s.line,
		rootLine:         s.rootLine,
		family:           s.family,
		bold:             s.bold,
		italic:           s.italic,
		mono:             s.mono,
		fg:               s.fg,
		explicitFg:       s.explicitFg,
		linkID:           s.linkID,
		vw:               s.vw,
		vh:               s.vh,
		visibilityHidden: s.visibilityHidden,
	}
}

// layoutMathTable implements MathML Core §3.5 (<mtable>, <mtr>, <mtd>).
func (l *layout) layoutMathTable(n *node, s style, availW, parentH float64) *mathItem {
	it := &mathItem{node: n, style: s}

	sx, sy := 0.0, 0.0
	if !s.collapse && hasExplicitBorderSpacing(n) {
		sx = float64(s.spacing[0])
		sy = float64(s.spacing[1])
	}

	type mtdCell struct {
		node     *node
		style    style
		anon     bool
		colSpan  int
		rowSpan  int
		col      int
		effRows  int
		border   [4]float64
		padding  [4]float64
		inner    *mathItem
		oofItems []*mathItem
		minW     float64
		maxW     float64
	}
	type mtrRow struct {
		node     *node
		style    style
		anon     bool
		cells    []mtdCell
		oofItems []*mathItem
	}

	var rows []mtrRow
	var tableOOF []*mathItem

	collectRowCells := func(rNode *node, rStyle style, rAnon bool, cellNodes []*node) mtrRow {
		row := mtrRow{node: rNode, style: rStyle, anon: rAnon}
		for _, c := range cellNodes {
			if c.tag == "" || c.pseudo != "" {
				continue
			}
			cs := l.mathStyled(c, rStyle)
			if cs.display == "none" {
				continue
			}
			if cs.position == "absolute" || cs.fixed {
				oof := l.layoutMathElement(c, cs, availW, parentH, mathStretchConstraint{}, false)
				row.oofItems = append(row.oofItems, oof)
				continue
			}
			if c.mathNS && c.tag == "mtd" && cs.display == "table-cell" {
				colSpan := parseMathSpanAttr(c.attrs["columnspan"], false)
				rowSpan := parseMathSpanAttr(c.attrs["rowspan"], true)
				_, cb, cp := resolveMathBoxEdges(cs, availW)
				inner := l.layoutMathMrow(c, mathAnonMrowStyle(cs), availW, parentH, mathStretchConstraint{}, false)
				inner.anon = true
				hPB := cb[1] + cb[3] + cp[1] + cp[3]
				cMinW := inner.minInline + hPB
				cMaxW := inner.maxInline + hPB
				if v, ok := resolveFloatLength(cs.width, -1); ok {
					wBorder := max(0, v) + hPB
					if cs.borderBox {
						wBorder = max(hPB, v)
					}
					cMinW = max(cMinW, wBorder)
					cMaxW = max(cMaxW, wBorder)
				}
				row.cells = append(row.cells, mtdCell{
					node:    c,
					style:   cs,
					colSpan: colSpan,
					rowSpan: rowSpan,
					border:  cb,
					padding: cp,
					inner:   inner,
					minW:    cMinW,
					maxW:    cMaxW,
				})
			} else {
				// Anonymous table-cell wrapper around non-<mtd> in-flow child inside <mtr>
				chItem := l.layoutMathElement(c, cs, availW, parentH, mathStretchConstraint{}, false)
				anonInner := &mathItem{
					anon:       true,
					style:      mathAnonMrowStyle(rStyle),
					minInline:  chItem.minInline,
					maxInline:  chItem.maxInline,
					inlineSize: chItem.inlineSize,
					ascent:     chItem.ascent,
					descent:    chItem.descent,
					inkAscent:  chItem.inkAscent,
					inkDescent: chItem.inkDescent,
					children:   []placedMathChild{{item: chItem, dx: 0, dy: 0}},
				}
				row.cells = append(row.cells, mtdCell{
					node:    c,
					style:   mathAnonMrowStyle(rStyle),
					anon:    true,
					colSpan: 1,
					rowSpan: 1,
					inner:   anonInner,
					minW:    chItem.minInline,
					maxW:    chItem.maxInline,
				})
			}
		}
		return row
	}

	var looseCells []*node
	flushLoose := func() {
		if len(looseCells) == 0 {
			return
		}
		anonRowSt := mathAnonMrowStyle(s)
		anonRowSt.display = "table-row"
		rows = append(rows, collectRowCells(n, anonRowSt, true, looseCells))
		looseCells = nil
	}

	for _, c := range n.children {
		if c.tag == "" || c.pseudo != "" {
			continue
		}
		rs := l.mathStyled(c, s)
		if rs.display == "none" {
			continue
		}
		if rs.position == "absolute" || rs.fixed {
			oof := l.layoutMathElement(c, rs, availW, parentH, mathStretchConstraint{}, false)
			tableOOF = append(tableOOF, oof)
			continue
		}
		if c.mathNS && c.tag == "mtr" && rs.display == "table-row" {
			flushLoose()
			rows = append(rows, collectRowCells(c, rs, false, c.children))
		} else {
			looseCells = append(looseCells, c)
		}
	}
	flushLoose()

	numRows := len(rows)
	maxCols := 1000
	occupied := make([]int, maxCols)
	numCols := 0

	for ri := range rows {
		cursor := 0
		for ci := range rows[ri].cells {
			if !l.tableStep() {
				break
			}
			cell := &rows[ri].cells[ci]
			cs := min(cell.colSpan, maxCols)
			rs := cell.rowSpan
			if rs == 0 {
				rs = numRows - ri
			} else {
				rs = min(rs, numRows-ri)
			}
			if rs < 1 {
				rs = 1
			}
			for cursor+cs <= maxCols {
				free := true
				for col := cursor; col < cursor+cs; col++ {
					if occupied[col] > ri {
						cursor = col + 1
						free = false
						break
					}
				}
				if free {
					break
				}
			}
			if cursor+cs > maxCols {
				cs = max(1, maxCols-cursor)
				if cursor >= maxCols {
					cursor = maxCols - 1
					cs = 1
				}
			}
			cell.col = cursor
			cell.colSpan = cs
			cell.effRows = rs
			for col := cursor; col < cursor+cs; col++ {
				occupied[col] = ri + rs
			}
			cursor += cs
			numCols = max(numCols, cursor)
		}
	}

	tm, tb, tp := resolveMathBoxEdges(s, availW)
	hExtra := tb[1] + tb[3] + tp[1] + tp[3]
	vExtra := tb[0] + tb[2] + tp[0] + tp[2]

	colMin := make([]float64, numCols)
	colPref := make([]float64, numCols)
	for ri := range rows {
		for ci := range rows[ri].cells {
			cell := &rows[ri].cells[ci]
			if cell.colSpan == 1 {
				colMin[cell.col] = max(colMin[cell.col], cell.minW)
				colPref[cell.col] = max(colPref[cell.col], cell.maxW)
			}
		}
	}
	for ri := range rows {
		for ci := range rows[ri].cells {
			cell := &rows[ri].cells[ci]
			if cell.colSpan > 1 {
				spreadFloatSpan(colMin, cell.col, cell.colSpan, max(0, cell.minW-float64(cell.colSpan-1)*sx))
				spreadFloatSpan(colPref, cell.col, cell.colSpan, max(0, cell.maxW-float64(cell.colSpan-1)*sx))
			}
		}
	}

	sumMin, sumPref := 0.0, 0.0
	for c := range numCols {
		sumMin += colMin[c]
		sumPref += colPref[c]
	}
	spacingTotalX := 0.0
	if numCols > 0 {
		spacingTotalX = float64(numCols+1) * sx
	}
	minTableCW := sumMin + spacingTotalX
	prefTableCW := sumPref + spacingTotalX

	usedTableCW := prefTableCW
	if availW > 0 {
		usedTableCW = max(minTableCW, min(availW, prefTableCW))
	}
	if v, ok := resolveFloatLength(s.width, availW); ok {
		if s.borderBox {
			usedTableCW = max(minTableCW, max(0, v-hExtra))
		} else {
			usedTableCW = max(minTableCW, max(0, v))
		}
	}
	if v, ok := resolveFloatLength(s.maxWidth, availW); ok {
		if s.borderBox {
			v = max(0, v-hExtra)
		}
		usedTableCW = max(minTableCW, min(usedTableCW, max(0, v)))
	}
	if v, ok := resolveFloatLength(s.minWidth, availW); ok {
		if s.borderBox {
			v = max(0, v-hExtra)
		}
		usedTableCW = max(usedTableCW, max(0, v))
	}

	colW := make([]float64, numCols)
	if numCols > 0 {
		availColsW := max(0, usedTableCW-spacingTotalX)
		if availColsW <= sumMin || sumPref <= sumMin {
			if sumMin > 0 {
				for c := range numCols {
					colW[c] = colMin[c] * availColsW / sumMin
				}
			} else {
				for c := range numCols {
					colW[c] = availColsW / float64(numCols)
				}
			}
		} else if availColsW < sumPref {
			ratio := (availColsW - sumMin) / (sumPref - sumMin)
			for c := range numCols {
				colW[c] = colMin[c] + (colPref[c]-colMin[c])*ratio
			}
		} else {
			extra := availColsW - sumPref
			if sumPref > 0 {
				for c := range numCols {
					colW[c] = colPref[c] + colPref[c]*extra/sumPref
				}
			} else {
				for c := range numCols {
					colW[c] = availColsW / float64(numCols)
				}
			}
		}
	}

	// Row baselines & heights
	rowAsc := make([]float64, numRows)
	rowDesc := make([]float64, numRows)
	rowHasBase := make([]bool, numRows)
	rowH := make([]float64, numRows)

	for ri := range rows {
		if v, ok := resolveFloatLength(rows[ri].style.height, parentH); ok && v > 0 {
			rowH[ri] = v
		}
		for ci := range rows[ri].cells {
			cell := &rows[ri].cells[ci]
			if cell.effRows != 1 {
				continue
			}
			vPB := cell.border[0] + cell.border[2] + cell.padding[0] + cell.padding[2]
			natH := cell.inner.ascent + cell.inner.descent + vPB
			if v, ok := resolveFloatLength(cell.style.height, parentH); ok && v > 0 {
				defH := v
				if !cell.style.borderBox {
					defH += vPB
				}
				natH = max(natH, defH)
			}
			if cell.style.vertical == "" || cell.style.vertical == "baseline" {
				cAsc := cell.border[0] + cell.padding[0] + cell.inner.ascent
				cDesc := max(natH-cAsc, cell.inner.descent+cell.padding[2]+cell.border[2])
				rowAsc[ri] = max(rowAsc[ri], cAsc)
				rowDesc[ri] = max(rowDesc[ri], cDesc)
				rowHasBase[ri] = true
			} else {
				rowH[ri] = max(rowH[ri], natH)
			}
		}
		if rowHasBase[ri] {
			rowH[ri] = max(rowH[ri], rowAsc[ri]+rowDesc[ri])
		}
	}

	// Second pass for multi-row (rowspan > 1) cells
	for ri := range rows {
		for ci := range rows[ri].cells {
			cell := &rows[ri].cells[ci]
			if cell.effRows <= 1 {
				continue
			}
			vPB := cell.border[0] + cell.border[2] + cell.padding[0] + cell.padding[2]
			natH := cell.inner.ascent + cell.inner.descent + vPB
			if v, ok := resolveFloatLength(cell.style.height, parentH); ok && v > 0 {
				defH := v
				if !cell.style.borderBox {
					defH += vPB
				}
				natH = max(natH, defH)
			}
			if cell.style.vertical == "" || cell.style.vertical == "baseline" {
				cAsc := cell.border[0] + cell.padding[0] + cell.inner.ascent
				if cAsc > rowAsc[ri] {
					rowAsc[ri] = cAsc
					rowHasBase[ri] = true
					rowH[ri] = max(rowH[ri], rowAsc[ri]+rowDesc[ri])
				}
			}
			reqSpanH := max(0, natH-float64(cell.effRows-1)*sy)
			spreadFloatSpan(rowH, ri, cell.effRows, reqSpanH)
		}
	}

	spacingTotalY := 0.0
	if numRows > 0 {
		spacingTotalY = float64(numRows+1) * sy
	}
	usedTableCH := spacingTotalY
	for r := range numRows {
		usedTableCH += rowH[r]
	}
	if v, ok := resolveFloatLength(s.height, parentH); ok {
		defCH := max(0, v)
		if s.borderBox {
			defCH = max(0, v-vExtra)
		}
		if defCH > usedTableCH && numRows > 0 {
			extraPerRow := (defCH - usedTableCH) / float64(numRows)
			for r := range numRows {
				rowH[r] += extraPerRow
			}
			usedTableCH = defCH
		} else if defCH < usedTableCH {
			usedTableCH = max(usedTableCH, defCH)
		}
	}
	if v, ok := resolveFloatLength(s.minHeight, parentH); ok {
		defCH := max(0, v)
		if s.borderBox {
			defCH = max(0, v-vExtra)
		}
		if defCH > usedTableCH && numRows > 0 {
			extraPerRow := (defCH - usedTableCH) / float64(numRows)
			for r := range numRows {
				rowH[r] += extraPerRow
			}
			usedTableCH = defCH
		}
	}

	colX := make([]float64, numCols+1)
	colX[0] = sx
	for c := range numCols {
		colX[c+1] = colX[c] + colW[c] + sx
	}
	rowY := make([]float64, numRows+1)
	rowY[0] = sy
	for r := range numRows {
		rowY[r+1] = rowY[r] + rowH[r] + sy
	}

	rtl := s.direction == "rtl"
	for _, oof := range tableOOF {
		it.children = append(it.children, placedMathChild{item: oof, outOfFlow: true})
	}

	for ri := range rows {
		row := &rows[ri]
		rowW := max(0, usedTableCW-2*sx)
		mtrItem := &mathItem{
			node:          row.node,
			style:         row.style,
			anon:          row.anon,
			minInline:     rowW,
			maxInline:     rowW,
			inlineSize:    rowW,
			ascent:        rowAsc[ri],
			descent:       rowH[ri] - rowAsc[ri],
			inkAscent:     rowAsc[ri],
			inkDescent:    rowH[ri] - rowAsc[ri],
			contentW:      rowW,
			contentH:      rowH[ri],
			contentAscent: rowAsc[ri],
		}
		for _, oof := range row.oofItems {
			mtrItem.children = append(mtrItem.children, placedMathChild{item: oof, outOfFlow: true})
		}
		for ci := range row.cells {
			cell := &row.cells[ci]
			startCol := cell.col
			endCol := cell.col + cell.colSpan
			if rtl {
				startCol = numCols - (cell.col + cell.colSpan)
				endCol = numCols - cell.col
			}
			cellX := colX[startCol]
			cellW := max(0, colX[endCol]-colX[startCol]-sx)
			cellH := max(0, rowY[ri+cell.effRows]-rowY[ri]-sy)

			hPB := cell.border[1] + cell.border[3] + cell.padding[1] + cell.padding[3]
			vPB := cell.border[0] + cell.border[2] + cell.padding[0] + cell.padding[2]
			cellCW := max(0, cellW-hPB)
			cellCH := max(0, cellH-vPB)

			innerDX := (cellCW - cell.inner.inlineSize) / 2.0
			switch cell.style.align {
			case "left":
				innerDX = 0
			case "right":
				innerDX = cellCW - cell.inner.inlineSize
			case "start":
				if cell.style.direction == "rtl" {
					innerDX = cellCW - cell.inner.inlineSize
				} else {
					innerDX = 0
				}
			case "end":
				if cell.style.direction == "rtl" {
					innerDX = 0
				} else {
					innerDX = cellCW - cell.inner.inlineSize
				}
			}

			var innerDY float64
			switch cell.style.vertical {
			case "top":
				innerDY = 0
			case "middle":
				innerDY = (cellCH - (cell.inner.ascent + cell.inner.descent)) / 2.0
			case "bottom":
				innerDY = cellCH - (cell.inner.ascent + cell.inner.descent)
			default:
				innerDY = (rowAsc[ri] - (cell.border[0] + cell.padding[0])) - cell.inner.ascent
			}

			mtdItem := &mathItem{
				node:          cell.node,
				style:         cell.style,
				anon:          cell.anon,
				border:        cell.border,
				padding:       cell.padding,
				minInline:     cellW,
				maxInline:     cellW,
				inlineSize:    cellW,
				ascent:        rowAsc[ri],
				descent:       cellH - rowAsc[ri],
				inkAscent:     rowAsc[ri],
				inkDescent:    cellH - rowAsc[ri],
				contentW:      cellCW,
				contentH:      cellCH,
				contentAscent: rowAsc[ri] - (cell.border[0] + cell.padding[0]),
			}
			for _, ch := range cell.inner.children {
				if ch.outOfFlow {
					mtdItem.children = append(mtdItem.children, placedMathChild{
						item:      ch.item,
						dx:        innerDX + ch.dx,
						dy:        innerDY + ch.dy,
						outOfFlow: true,
					})
					continue
				}
				mtdItem.children = append(mtdItem.children, placedMathChild{
					item: ch.item,
					dx:   innerDX + ch.dx,
					dy:   innerDY + ch.dy,
				})
			}
			mtrItem.children = append(mtrItem.children, placedMathChild{
				item: mtdItem,
				dx:   cellX - sx,
				dy:   0,
			})
		}
		it.children = append(it.children, placedMathChild{
			item: mtrItem,
			dx:   sx,
			dy:   rowY[ri],
		})
	}

	// MathML Core §3.5.1: Center of <mtable> border box is aligned with the math axis.
	mf := l.firstMathFont(s)
	fs := s.mathFontSize
	if fs <= 0 {
		fs = float64(s.size)
	}
	axisH := mf.constants(fs).axisHeight

	it.margin, it.border, it.padding = tm, tb, tp
	it.contentW = usedTableCW
	it.contentH = usedTableCH

	minCW := minTableCW
	maxCW := prefTableCW
	if v, ok := resolveFloatLength(s.width, -1); ok {
		wC := max(0, v)
		if s.borderBox {
			wC = max(0, v-hExtra)
		}
		minCW = max(minCW, wC)
		maxCW = max(minCW, wC)
	}
	if v, ok := resolveFloatLength(s.minWidth, -1); ok {
		wC := max(0, v)
		if s.borderBox {
			wC = max(0, v-hExtra)
		}
		minCW = max(minCW, wC)
		maxCW = max(maxCW, wC)
	}
	inlineMarginExtra := hExtra + tm[1] + tm[3]
	it.minInline = max(0, minCW+inlineMarginExtra)
	it.maxInline = max(0, maxCW+inlineMarginExtra)
	it.inlineSize = max(0, usedTableCW+inlineMarginExtra)

	borderH := usedTableCH + vExtra
	borderAsc := borderH/2.0 + axisH
	borderDesc := borderH - borderAsc
	it.contentAscent = borderAsc - (tb[0] + tp[0])
	it.ascent = borderAsc + tm[0]
	it.descent = borderDesc + tm[2]
	it.inkAscent = borderAsc
	it.inkDescent = borderDesc
	return it
}

func spreadFloatSpan(sizes []float64, start, span int, req float64) {
	if span <= 0 || start < 0 || start+span > len(sizes) {
		return
	}
	cur := 0.0
	for i := start; i < start+span; i++ {
		cur += sizes[i]
	}
	if cur >= req {
		return
	}
	add := (req - cur) / float64(span)
	for i := start; i < start+span; i++ {
		sizes[i] += add
	}
}
