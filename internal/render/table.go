package render

import "fmt"

// A block is a run of bands that occupy one header, detail row, or footer.
type bandBlock struct {
	bands  []Band
	height float64
}

func (b *bandBlock) add(band Band, height float64) {
	b.bands = append(b.bands, band)
	b.height += height
}

func (r *renderer) drawBlock(block bandBlock, ctx renderContext) error {
	for _, band := range block.bands {
		if err := r.drawFlowBand(band, ctx); err != nil {
			return err
		}
	}
	return nil
}

type tableBands struct {
	header, repeatedHeader bandBlock
	group, repeatedGroup   bandBlock
	detail, footer         bandBlock
}

// Child bands inherit their parent's placement and repetition.
func (r *renderer) tableBands(section []Band) tableBands {
	var table tableBands
	var kind BandKind
	var repeat bool
	for _, band := range section {
		if band.Kind != BandChild {
			kind, repeat = band.Kind, band.RepeatOnPageBreak
		}
		height := r.u(band.Height)
		switch kind {
		case BandTableHeader:
			table.header.add(band, height)
			if repeat {
				table.repeatedHeader.add(band, height)
			}
		case BandGroupHeader:
			table.group.add(band, height)
			if repeat {
				table.repeatedGroup.add(band, height)
			}
		case BandDetail:
			table.detail.add(band, height)
		case BandGroupFooter:
			table.footer.add(band, height)
		}
	}
	return table
}

// renderTable uses the physical page cursor in both passes. Headers bind to the
// first row of their table or group, including when reprinted on a later page.
func (r *renderer) renderTable(section []Band, source string, grouping *Band, base renderContext) error {
	table := r.tableBands(section)
	scopedTable := len(table.header.bands) > 0
	// Only explicit tables let a row opt out of grouping by omitting a column.
	var requiredColumns []string
	if scopedTable && grouping != nil && groupExpression(*grouping) == "" {
		requiredColumns = grouping.GroupBy
	}
	capacity := r.contentBottom - r.contentTop + pageFitTolerance
	groupCtx, rowCtx := cloneContext(base), cloneContext(base)
	for groupIndex, rows := range r.groupRows(grouping, source, base, requiredColumns) {
		groupCtx[source] = rows[0]
		grouped := grouping != nil && hasColumns(rows[0], requiredColumns)
		heading, repeatHeading, footer := table.group, table.repeatedGroup, table.footer
		if !grouped {
			heading, repeatHeading, footer = bandBlock{}, bandBlock{}, bandBlock{}
		}
		for rowIndex, row := range rows {
			rowCtx[source] = row
			var columns, groupTitle bandBlock
			freshColumns, freshGroup := table.repeatedHeader, repeatHeading
			required := table.detail.height
			if rowIndex == len(rows)-1 {
				required += footer.height
			}
			if rowIndex == 0 {
				groupTitle, freshGroup = heading, heading
				if groupIndex == 0 {
					columns, freshColumns = table.header, table.header
				}
				whole := float64(len(rows))*table.detail.height + footer.height
				if scopedTable && grouped && freshColumns.height+heading.height+whole <= capacity {
					required = whole
				}
			}
			if r.contentY+columns.height+groupTitle.height+required > r.contentBottom+pageFitTolerance {
				if freshColumns.height+freshGroup.height+required > capacity {
					return fmt.Errorf("table %q: row %d of group %d exceeds the printable page area with its required bands", section[0].ID, rowIndex+1, groupIndex+1)
				}
				if err := r.addPage(rowCtx); err != nil {
					return err
				}
				columns, groupTitle = freshColumns, freshGroup
			}
			if err := r.drawBlock(columns, base); err != nil {
				return err
			}
			if err := r.drawBlock(groupTitle, groupCtx); err != nil {
				return err
			}
			if err := r.drawBlock(table.detail, rowCtx); err != nil {
				return err
			}
		}
		if err := r.drawBlock(footer, groupCtx); err != nil {
			return err
		}
	}
	return nil
}
