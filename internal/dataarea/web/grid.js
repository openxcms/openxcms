// Adapted from the FiveQL editor (index.html). Original rights retained by FiveQL.
// Scoped per editor. The host owns the worker, disclosure, and query lifecycle.
// part is the SELECT being edited: its clauses, its tables and the sort of the
// whole query.
function queryGrid(part, signal, update) {
let lastControl = "";
let griddata = [];
const quoteIdent = name => statement.quote(String(name));
const criteriagrid = {
  // Configuration constants
  ROW_HEIGHT: 30,
  SCROLLBAR_WIDTH: 20,
  LOGOP_WIDTH: 40,
  CONTRACTED_LOGOP_WIDTH: 20,
  SUBGROUP_WIDTH: 16,   // the thin "drag to make a sub-group" column

  // State variables
  selectedCells: new Set(),
  isDragging: false,
  startCell: null,
  contractedLogop: true,
  // Column index of the thin sub-group "drag handle" column (to the right of the root
  // conjunction), or -1 when not shown. Set by create() when there are 3+ condition rows.
  subgroupCol: -1,
  // "<Table> Exists" join-type rows live here (ordered), separate from the condition
  // AST: they render at the TOP of the grid on their own (no AND/OR grouping) and only
  // switch their table's join to INNER (see ui.js walktree / innerJoinTables).
  existsTables: [],

  // Metadata configuration
  metadata: {
    "c0": { editable: true },
    "c1": { editable: true, width: 40 },
    "c2": { editable: true },
    "c3": { width: 40, logop: 1, label: "" }
  },

  setupEventListeners() {
    document.addEventListener('mousemove', this.handleMouseMove.bind(this), {signal});
    document.addEventListener('mouseup', this.handleMouseUp.bind(this), {signal});
  },

  // Main create method - clears SVG and redraws with new AST
  create(ast) {
    this.ast = ast;
    // Clear existing grid
    const grid = document.getElementById('grid-content');
    if (!grid) {

      return;
    }
    grid.replaceChildren();

    // Drop all per-cell metadata (any key naming a specific row, e.g. "c4r0,c4r1" group
    // cells, "c3r2" NOT cells, sub-group selectable slots) before rebuilding this render's.
    // Column-level config (c0..c3) has no row and is kept. Without this, stale grouping
    // keys from a previous render linger and corrupt regenerateAST's metadata-based
    // reconstruction of the AND/OR nesting (and the width/label lookups).
    for (const key in this.metadata) {
      if (/r\d/.test(key)) delete this.metadata[key];
    }

    let expressions, operators, operatorScopes, maxDepth, currentCols, currentRows;
    const isEmptyAST = !ast || typeof ast !== 'object' || Object.keys(ast).length === 0;
    if (isEmptyAST) {
      // No criteria yet: show ONLY the "+" bar (no placeholder row). Clicking the
      // bar adds an empty criteria row (see addEmptyRow / the bar click handler).
      expressions = [];
      operators = [];
      operatorScopes = [];
      maxDepth = 0;
      currentCols = 4;
      currentRows = 0;
    } else {
      // Add row numbers to AST nodes
      this.addRowNumbers(ast);
      // Find max depth and add level attributes
      maxDepth = this.findMaxDepth(ast);
      this.addLevelAttributes(ast, maxDepth);
      // Get all expressions and operators from AST
      ({ expressions, operators, operatorScopes } = this.collectExpressionsAndOperators(ast));
      currentCols = maxDepth + 4;
      currentRows = this.countExpressionNodes(ast, 0);
    }

    // Prepend the standalone "<Table> Exists" rows at the TOP. They aren't part of the
    // condition AST or its AND/OR grouping; the condition rows (and every grouping cell)
    // are therefore offset DOWN by E rows.
    const existsTables = Array.isArray(this.existsTables) ? this.existsTables : [];
    const E = existsTables.length;
    const existsExprs = existsTables.map(t => ({ left: t, operator: '', right: 'Exists', not: (this.notExistsTables || []).includes(t), exists: true }));
    expressions = existsExprs.concat(expressions);
    currentRows = expressions.length; // total rows = exists + conditions

    // A grouping operator (AND / OR / the contracted "&") only makes sense across two
    // or more condition rows — a conjunction over a single criterion is meaningless.
    // The AST can momentarily be a LogicalExpression wrapping one child, which would
    // otherwise render a grouping column with a stray "&"; drop the grouping column
    // and its operator scopes entirely until there are at least 2 condition rows.
    if (currentRows - E < 2) {
      operatorScopes = [];
      currentCols = 4;
    }

    // N predicates have room for N-1 connectors. Higher column numbers
    // render farther left; the root stays leftmost and children branch right.
    currentCols = 4 + Math.max(0, currentRows - E - 1);
    this.subgroupCol = currentRows - E >= 3 ? currentCols - 2 : -1;
    this.subgroupColEmpty = maxDepth < 2;

    // Add operator metadata based on AST
    operatorScopes.forEach((scope, index) => {
      // Map this scope to its grouping column by the AST node's own nesting level (stored
      // on the scope), NOT by re-finding a node with the same operator name: two groups
      // can share an operator (e.g. root AND + a sub-group cycled to AND), and
      // findOperatorNode would collide and collapse the sub-group onto the root's column.
      const level = (typeof scope.level === 'number')
        ? scope.level
        : (this.findOperatorNode(ast, scope.operator) || { level: maxDepth }).level;
      const col = currentCols - 1 - (maxDepth - level);

      // Offset every grouping cell down past the exists rows. The root (first scope)
      // spans all CONDITION rows (E .. currentRows-1), never the exists rows.
      let startRow = scope.startRow + E;
      let endRow = scope.endRow + E;
      if (index === 0) {
        startRow = E;
        endRow = currentRows - 1;
      }

      const cellIds = [];
      for (let row = startRow; row <= endRow; row++) {
        cellIds.push(`c${col}r${row}`);
      }

      // Subgroups keep their own expansion state through AST rebuilds.
      const contracted = index === 0 ? this.contractedLogop : !scope.connectorExpanded;
      if (contracted && scope.operator === 'AND' && !scope.not) {
        this.metadata[cellIds.join(',')] = {
          backcolor: "#eeeeff",
          consolidated: true,
          label: '&',
          logop: 2,
          not: scope.not,
          width: this.CONTRACTED_LOGOP_WIDTH
        };
      } else {
        // A negated group shows as "!AND" / "!OR" in the grouping cell itself (this is
        // how regenerateAST recovers the group's NOT — by stripping a leading "!" from
        // the grouping label). Do NOT also stamp a NOT into the c3 column for the group,
        // or regenerateAST would misread it as the first *condition's* NOT.
        this.metadata[cellIds.join(',')] = {
          backcolor: "#eeeeff",
          consolidated: true,
          label: (scope.not ? '!' : '') + scope.operator,
          logop: 2,
          not: scope.not,
          width: this.LOGOP_WIDTH
        };
      }
    });

    // Mark the empty cells of the sub-group column as selectable drag targets — the cells
    // that aren't already part of a consolidated sub-group. Dragging a contiguous range
    // here wraps those rows in an OR sub-group (handleMouseUp). First clear any stale
    // selectable flags from a previous render so they don't linger on the wrong column.
    for (const key in this.metadata) {
      if (this.metadata[key] && this.metadata[key].subgroupSlot) {
        delete this.metadata[key].selectable;
        delete this.metadata[key].subgroupSlot;
      }
    }
    if (this.subgroupCol >= 0) {
      for (let sc = 4; sc <= this.subgroupCol; sc++) {
      for (let row = E; row < currentRows; row++) {
        const cid = `c${sc}r${row}`;
        let covered = false;
        for (const key in this.metadata) {
          if (this.metadata[key] && this.metadata[key].consolidated === true && key.split(',').includes(cid)) { covered = true; break; }
        }
        if (!covered) this.metadata[cid] = { ...(this.metadata[cid] || {}), selectable: true, subgroupSlot: true };
      }
    }

    }

    // Set NOT labels for expressions with not:true, and clear them for not:false
    expressions.forEach((expr, row) => {
      const cellKey = `c3r${row}`;
      if (expr.not) {
        this.metadata[cellKey] = {
          ...this.metadata[cellKey],
          width: 40,
          logop: 1,
          label: "NOT"
        };
      } else {
        // Explicitly clear NOT label for rows where not is false
        this.metadata[cellKey] = {
          ...this.metadata[cellKey],
          width: 40,
          logop: 1,
          label: ""
        };
      }
    });

    // (A group's NOT is shown as "!AND"/"!OR" in the grouping cell above — not as a
    // NOT in the c3 column, which is reserved for each condition row's own NOT.)

    // The bottom "+" bar is half a normal row tall and theme-aware (the rest of
    // the SVG grid uses hard-coded light colors).
    const darkMode = document.documentElement.getAttribute('data-theme') === 'dark';
    const BAR_HEIGHT = 24; // match #temptable-bar height exactly
    const barFill = darkMode ? '#2a2a2b' : '#eef0f2';
    const barHover = darkMode ? '#333333' : '#e2e6ea';
    const barBorderColor = darkMode ? '#3c3c3c' : '#dee2e6';
    const plusColor = darkMode ? '#0099FF' : '#0062E6';
    // Always add one extra (half-height) empty row at the bottom for new criteria
    const totalHeight = currentRows * this.ROW_HEIGHT + BAR_HEIGHT;
    const needsScrollbar = totalHeight >= 300 - 2;

    // Find the container column for the SVG (middle col-12 col-md-6)
    const svg = document.getElementById('where');
    // Find the parent column (should be the .col containing the SVG)
    let svgContainer = svg.closest('.criteria');
    let dynamicWidth = 500; // fallback
    if (svgContainer) {
      // Use clientWidth to get the actual rendered width
      dynamicWidth = svgContainer.clientWidth || svgContainer.getBoundingClientRect().width || 500;
    }
    // Calculate known widths and remaining space
    const knownWidths = this.getKnownCellWidths(currentCols);
    const totalKnownWidth = knownWidths.reduce((sum, width) => sum + width, 0);
    const remainingWidth = dynamicWidth - totalKnownWidth;
    const unknownColCount = currentCols - knownWidths.length;
    const defaultWidth = unknownColCount > 0 ? remainingWidth / unknownColCount : 0;
    // Set SVG dimensions
    svg.setAttribute('width', dynamicWidth);
    svg.setAttribute('height', totalHeight);

    // Create cells for existing rows
    for (let row = 0; row < currentRows; row++) {
      const expression = expressions[row];
      let currentX = 0;

      // Iterate columns from right to left
      for (let col = currentCols - 1; col >= 0; col--) {
        // Get width from metadata or use calculated default
        const colKey = `c${col}`;
        let cellWidth;
        if (col >= 4) {
          cellWidth = this.logopColWidth(col);
        } else if (this.metadata[colKey]?.width) {
          cellWidth = this.metadata[colKey].width;
        } else {
          cellWidth = defaultWidth;
        }

        const isLastColumn = col === 0;
        const adjustedWidth = isLastColumn && needsScrollbar ?
          cellWidth - this.SCROLLBAR_WIDTH :
          cellWidth;

        // Apply metadata-based styling
        const cellKey = `c${col}r${row}`;
        let cellColor = '#ffffff';
        let isConsolidated = false;
        let consolidatedGroup = null;
        let consolidatedLabel = null;
        let isMiddleCell = false;
        let isSubgroupSlot = false;

        // Check for cell-specific metadata
        for (const key in this.metadata) {
          const cellIds = key.split(',');
          if (cellIds.includes(cellKey)) {
            if (this.metadata[key].backcolor) {
              cellColor = this.metadata[key].backcolor;
            }
            if (this.metadata[key].subgroupSlot === true) {
              isSubgroupSlot = true;
              cellColor = '#f0f1f7'; // faint tint so the drag-handle column is visible
            }
            if (this.metadata[key].consolidated === true) {
              isConsolidated = true;
              consolidatedGroup = cellIds;
              consolidatedLabel = this.metadata[key].label;
              // Check if this is the middle cell of the group
              const cellIndex = cellIds.indexOf(cellKey);
              isMiddleCell = cellIndex === Math.floor(cellIds.length / 2);
            }
            break;
          }
        }

        // Create the rect element - this will capture all clicks in the cell area
        const cell = document.createElementNS("http://www.w3.org/2000/svg", "rect");
        cell.setAttribute("x", currentX);
        cell.setAttribute("y", row * this.ROW_HEIGHT);
        cell.setAttribute("width", adjustedWidth);
        cell.setAttribute("height", this.ROW_HEIGHT);
        cell.setAttribute("fill", cellColor);
        cell.setAttribute("stroke", "#ddd");
        cell.setAttribute("stroke-width", "1");
        cell.setAttribute("data-id", `c${col}r${row}`);
        cell.id = `cell-${col}-${row}`;
        cell.style.cursor = "pointer";
        // Ensure rect captures all pointer events - explicitly set to capture all
        cell.setAttribute("pointer-events", "all");
        cell.style.pointerEvents = "all";
        // Make sure fill is not transparent so it's clickable
        cell.setAttribute("fill-opacity", "1");
        // Add a class for debugging
        cell.classList.add('grid-cell');
        if (isSubgroupSlot) cell.classList.add('subgroup-slot');

        // Handle consolidated cells - hide horizontal borders between cells in the same group
        if (isConsolidated && consolidatedGroup) {
          const cellIndex = consolidatedGroup.indexOf(cellKey);
          if (consolidatedGroup.length > 1) {
            // Hide top border if not the first cell in the group
            if (cellIndex > 0) {
              cell.setAttribute("stroke-dasharray", `0,${adjustedWidth},0,${this.ROW_HEIGHT},0,${adjustedWidth},0,${this.ROW_HEIGHT}`);
            }
            // Hide bottom border if not the last cell in the group
            if (cellIndex < consolidatedGroup.length - 1) {
              cell.setAttribute("stroke-dasharray", `0,${adjustedWidth},0,${this.ROW_HEIGHT},0,${adjustedWidth},0,${this.ROW_HEIGHT}`);
            }
          }
        }

        // Add cell data - text element
        const text = document.createElementNS("http://www.w3.org/2000/svg", "text");
        text.setAttribute("x", currentX + adjustedWidth/2);
        text.setAttribute("text-anchor", "middle");
        text.setAttribute("dominant-baseline", "middle");

        // Set text content based on column and metadata
        if (isConsolidated && isMiddleCell && consolidatedLabel) {
          // Vertically center the label across the WHOLE consolidated group. The middle
          // cell hosts the single label, but its y is set to the group's center (rows
          // minR..maxR span minR*H .. (maxR+1)*H, so the center is ((minR+maxR+1)/2)*H).
          const groupRows = consolidatedGroup
            .map(id => parseInt(id.split('r')[1], 10))
            .filter(n => !isNaN(n));
          const minR = Math.min.apply(null, groupRows);
          const maxR = Math.max.apply(null, groupRows);
          text.setAttribute("y", ((minR + maxR + 1) / 2) * this.ROW_HEIGHT);
          text.textContent = consolidatedLabel;
        } else if (isConsolidated) {
          text.textContent = "";
        } else if (col === 0) {  // Leftmost column (c0)
          text.setAttribute("y", row * this.ROW_HEIGHT + this.ROW_HEIGHT/2);
          text.textContent = expression.right;
        } else if (col === 1) {  // Second from left (c1)
          text.setAttribute("y", row * this.ROW_HEIGHT + this.ROW_HEIGHT/2);
          text.textContent = expression.operator;
        } else if (col === 2) {  // Third from left (c2)
          text.setAttribute("y", row * this.ROW_HEIGHT + this.ROW_HEIGHT/2);
          text.textContent = expression.left;
        } else if (col === 3) {  // NOT column (c3)
          text.setAttribute("y", row * this.ROW_HEIGHT + this.ROW_HEIGHT/2 + 2);
          // Check for cell-specific metadata first
          const cellKey = `c3r${row}`;
          if (this.metadata[cellKey] && this.metadata[cellKey].label !== undefined) {
            text.textContent = this.metadata[cellKey].label;
          } else if (this.metadata['c3'] && this.metadata['c3'].label !== undefined) {
            text.textContent = this.metadata['c3'].label;
          }
        }

        text.style.overflow = "hidden";
        text.style.textOverflow = "ellipsis";
        text.style.whiteSpace = "nowrap";
        // Text should not block clicks - let them pass through to rect
        text.setAttribute("pointer-events", "none");
        text.style.pointerEvents = "none";

        // Horizontal alignment for the consolidated label (its y is already the group's
        // vertical center, set above — no transform, which previously pushed it ~12px up).
        if (isConsolidated) {
          text.style.textAnchor = "middle";
          text.style.dominantBaseline = "middle";
        }

        text.setAttribute("width", adjustedWidth - 4);

        // Add event listeners directly to the rect - it covers the entire cell area
        cell.addEventListener('click', (e) => {
          this.handleCellClick(e);
        });
        cell.addEventListener('mousedown', (e) => {
          this.handleMouseDown(e);
        });
        cell.addEventListener('mouseenter', (e) => {
          cell.setAttribute("fill-opacity", "0.9");
        });
        cell.addEventListener('mouseleave', (e) => {
          cell.setAttribute("fill-opacity", "1");
        });

        // Append rect first, then text (rect is background layer)
        grid.appendChild(cell);
        grid.appendChild(text);

        // One close control at the top-right of each subgroup, never the root.
        if (isConsolidated && col < currentCols - 1 && cellKey === consolidatedGroup[0]) {
          const close = document.createElementNS("http://www.w3.org/2000/svg", "text");
          close.setAttribute('x', currentX + adjustedWidth - 3);
          close.setAttribute('y', row * this.ROW_HEIGHT + 11);
          close.setAttribute('text-anchor', 'end');
          close.setAttribute('class', 'criteria-subgroup-delete');
          close.setAttribute('role', 'button');
          close.setAttribute('tabindex', '0');
          close.setAttribute('aria-label', messages.remove);
          close.style.fontSize = '12px';
          close.style.fill = darkMode ? '#a0a0a0' : '#666666';
          close.style.cursor = 'pointer';
          close.style.pointerEvents = 'all';
          close.textContent = '×';
          const remove = (e) => {
            e.preventDefault();
            e.stopPropagation();
            this.removeSubgroup(consolidatedGroup.join(','));
          };
          close.addEventListener('mousedown', e => e.stopPropagation());
          close.addEventListener('click', remove);
          close.addEventListener('keydown', e => {
            if (e.key === 'Enter' || e.key === ' ') remove(e);
          });
          grid.appendChild(close);
        }

        currentX += adjustedWidth;
      }

      // Per-row delete "×" on the far right — faint until hovered (CSS), removes the row.
      const del = document.createElementNS("http://www.w3.org/2000/svg", "text");
      del.setAttribute("x", currentX - 9);
      del.setAttribute("y", row * this.ROW_HEIGHT + this.ROW_HEIGHT / 2);
      del.setAttribute("text-anchor", "middle");
      del.setAttribute("dominant-baseline", "middle");
      del.setAttribute("class", "criteria-row-delete");
      del.textContent = "×"; // ×
      del.style.cursor = "pointer";
      del.addEventListener('click', (e) => {
        e.stopPropagation();
        this.removeRow(row);
      });
      control(del, 'remove' + row, messages.remove + ' ' + (row + 1));
      grid.appendChild(del);
    }

    // Always add an empty row at the bottom for creating new criteria
    const emptyRowIndex = currentRows;
    let currentX = 0;
    for (let col = currentCols - 1; col >= 0; col--) {
      // Get width from metadata or use calculated default
      const colKey = `c${col}`;
      let cellWidth;
      if (col >= 4) {
        cellWidth = this.logopColWidth(col);
      } else if (this.metadata[colKey]?.width) {
        cellWidth = this.metadata[colKey].width;
      } else {
        cellWidth = defaultWidth;
      }

      const isLastColumn = col === 0;
      const adjustedWidth = isLastColumn && needsScrollbar ?
        cellWidth - this.SCROLLBAR_WIDTH :
        cellWidth;

      // Create the rect element for the empty row
      const cell = document.createElementNS("http://www.w3.org/2000/svg", "rect");
      cell.setAttribute("x", currentX);
      cell.setAttribute("y", emptyRowIndex * this.ROW_HEIGHT);
      cell.setAttribute("width", adjustedWidth);
      cell.setAttribute("height", BAR_HEIGHT);
      cell.setAttribute("fill", barFill);   // bar background (matches #temptable-bar)
      cell.setAttribute("stroke", barFill); // hide internal cell borders so the row reads as one bar
      cell.setAttribute("stroke-width", "1");
      cell.setAttribute("data-id", `c${col}r${emptyRowIndex}`);
      cell.id = `cell-${col}-${emptyRowIndex}`;
      cell.style.cursor = "pointer";
      cell.setAttribute("pointer-events", "all");
      cell.style.pointerEvents = "all";
      cell.setAttribute("fill-opacity", "1");
      cell.classList.add('grid-cell');

      // Add text element
      const text = document.createElementNS("http://www.w3.org/2000/svg", "text");
      text.setAttribute("x", currentX + adjustedWidth/2);
      text.setAttribute("y", emptyRowIndex * this.ROW_HEIGHT + this.ROW_HEIGHT/2);
      text.setAttribute("text-anchor", "middle");
      text.setAttribute("dominant-baseline", "middle");

      // No per-cell text: the empty row renders as a single "+" bar, drawn once
      // after this loop (see below).
      text.textContent = "";

      text.style.overflow = "hidden";
      text.style.textOverflow = "ellipsis";
      text.style.whiteSpace = "nowrap";
      text.setAttribute("pointer-events", "none");
      text.style.pointerEvents = "none";
      text.setAttribute("width", adjustedWidth - 4);

      // Clicking anywhere on the "+" bar adds a new empty criteria row.
      cell.addEventListener('click', (e) => {
        this.addEmptyRow();
      });
      // Hover darkens the whole bar (matches #temptable-bar:hover)
      cell.addEventListener('mouseenter', (e) => {
        cell.setAttribute("fill", barHover);
      });
      cell.addEventListener('mouseleave', (e) => {
        cell.setAttribute("fill", barFill);
      });

      grid.appendChild(cell);
      grid.appendChild(text);

      currentX += adjustedWidth;
    }

    // Render the empty row as a single "+" bar (mirrors the #temptable-bar at the
    // bottom of the Selection Area): a top border plus one centered blue "+".
    const emptyRowTop = emptyRowIndex * this.ROW_HEIGHT;
    const barBorder = document.createElementNS("http://www.w3.org/2000/svg", "line");
    barBorder.setAttribute("x1", 0);
    barBorder.setAttribute("y1", emptyRowTop);
    barBorder.setAttribute("x2", dynamicWidth);
    barBorder.setAttribute("y2", emptyRowTop);
    barBorder.setAttribute("stroke", barBorderColor);
    barBorder.setAttribute("stroke-width", "1");
    barBorder.setAttribute("pointer-events", "none");
    grid.appendChild(barBorder);

    const plus = document.createElementNS("http://www.w3.org/2000/svg", "text");
    plus.setAttribute("x", dynamicWidth / 2);
    plus.setAttribute("y", emptyRowTop + BAR_HEIGHT / 2 + 1);
    plus.setAttribute("text-anchor", "middle");
    plus.setAttribute("dominant-baseline", "middle");
    // Inline style (not a fill attribute) so the blue beats the dark-mode
    // "#where text { fill:#d4d4d4 }" rule in styles.css.
    plus.style.fill = plusColor;
    plus.setAttribute("font-size", "16");
    plus.setAttribute("font-weight", "700");
    plus.setAttribute("pointer-events", "none"); // clicks pass through to the cell beneath
    plus.textContent = "+";
    grid.appendChild(plus);

    // Draw vertical lines at each column boundary
    let x = 0;
    for (let col = currentCols - 1; col >= 0; col--) {
      let colKey = `c${col}`;
      let colWidth;
      if (col >= 4) {
        colWidth = this.logopColWidth(col);
      } else if (this.metadata[colKey]?.width) {
        colWidth = this.metadata[colKey].width;
      } else {
        colWidth = (dynamicWidth - this.getKnownCellWidths(currentCols).reduce((sum, width) => sum + width, 0)) / (currentCols - this.getKnownCellWidths(currentCols).length);
      }
      // Draw the vertical line
      const vLine = document.createElementNS("http://www.w3.org/2000/svg", "line");
      vLine.setAttribute("x1", x);
      vLine.setAttribute("y1", 0);
      vLine.setAttribute("x2", x);
      vLine.setAttribute("y2", emptyRowTop); // stop above the "+" bar (no internal dividers there)
      vLine.setAttribute("stroke", "#ddd");
      vLine.setAttribute("stroke-width", "1");
      vLine.setAttribute("pointer-events", "none"); // Don't block clicks on cells
      grid.appendChild(vLine);
      x += colWidth;
    }
    // Draw the rightmost border
    const rightLine = document.createElementNS("http://www.w3.org/2000/svg", "line");
    rightLine.setAttribute("x1", dynamicWidth);
    rightLine.setAttribute("y1", 0);
    rightLine.setAttribute("x2", dynamicWidth);
    rightLine.setAttribute("y2", emptyRowTop); // don't border the "+" bar on the right
    rightLine.setAttribute("stroke", "#ddd");
    rightLine.setAttribute("stroke-width", "1");
    rightLine.setAttribute("pointer-events", "none"); // Don't block clicks on cells
    grid.appendChild(rightLine);
  },

  // Remove only this grouping range; regeneration retains its leaves and descendants.
  removeSubgroup(key) {
    const group = this.metadata[key];
    if (!group || !group.consolidated || group.logop !== 2) return;
    const col = Number(key.match(/^c(\d+)r/)?.[1]);
    const root = this.readGroupingScopes(this.existsTables.length)[0];
    if (!root || col >= root.col) return;
    delete this.metadata[key];
    this.regenerateAST();
  },

  // Append a blank criteria row to the current AST and redraw. Called when the
  // user clicks the "+" bar; the new row's empty field is ignored by SQL
  // generation (astToWhereClause) until the user fills it in.
  addEmptyRow() {
    const emptyExpr = {
      type: 'Expression',
      operator: '=',
      left: { type: 'Identifier', name: '' },
      right: { type: 'Literal', value: '' },
      not: false
    };
    const ast = this.ast;
    let newAst;
    if (!ast || typeof ast !== 'object' || Object.keys(ast).length === 0) {
      newAst = emptyExpr;
    } else if (ast.type === 'Expression') {
      newAst = { type: 'LogicalExpression', operator: 'AND', children: [ast, emptyExpr] };
    } else if (ast.type === 'LogicalExpression') {
      newAst = {
        type: 'LogicalExpression',
        operator: ast.operator || 'AND',
        not: ast.not || false,
        children: [...(ast.children || []), emptyExpr]
      };
    } else {
      newAst = emptyExpr;
    }
    this.create(newAst);
  },

  // Helper methods
  addRowNumbers(node, currentRow = 0) {
    if (!node) return currentRow;

    if (node.type === "Expression") {
      node.row = currentRow;
      return currentRow + 1;
    }

    if (node.type === "LogicalExpression" && node.children) {
      for (const child of node.children) {
        currentRow = this.addRowNumbers(child, currentRow);
      }
    }

    return currentRow;
  },

  findMaxDepth(node, currentDepth = 0) {
    if (!node) return currentDepth;

    let maxDepth = currentDepth;

    if (node.type === "LogicalExpression" && node.children) {
      for (const child of node.children) {
        maxDepth = Math.max(maxDepth, this.findMaxDepth(child, currentDepth + 1));
      }
    }

    return maxDepth;
  },

  addLevelAttributes(node, currentLevel) {
    if (!node) return;

    node.level = currentLevel;

    if (node.type === "LogicalExpression" && node.children) {
      for (const child of node.children) {
        this.addLevelAttributes(child, currentLevel - 1);
      }
    }
  },

  collectExpressionsAndOperators(node, expressions = [], operators = [], operatorScopes = []) {
    if (!node) return { expressions, operators, operatorScopes };

    if ((node.type ?? '') === "Expression") {
      // Check if node.right and node.left exist before accessing their properties
      if (!node.right || !node.left) {

        return { expressions, operators, operatorScopes };
      }
      expressions.push({
        right: node.right.value ?? node.right ?? '',
        operator: node.operator ?? '=',
        left: node.left.name ?? node.left ?? '',
        not: node.not || false,
        exists: node.exists || false
      });
    } else if ((node.operator ?? '') === "=" && node.type !== "LogicalExpression") {
      // Handle direct equality expressions (not LogicalExpression)
      if (!node.right || !node.left) {

        return { expressions, operators, operatorScopes };
      }
      expressions.push({
        right: node.right.value ?? node.right ?? '',
        operator: node.operator,
        left: node.left.name ?? node.left ?? '',
        not: node.not || false,
        exists: node.exists || false
      });
    }

    // Collect operators in depth-first order
    if (node.type === "LogicalExpression") {
      operators.push(node.operator);
      // Reserve this group's scope (pushed pre-order so the root stays at index 0, which
      // create() relies on), then fill in endRow AFTER its children are counted so the
      // span is exact for multi-child groups and 3+-row sub-groups. (The old "+1" guess
      // only spanned correctly for exactly two children.)
      const scope = {
        operator: node.operator,
        // `level` is this node's actual nesting depth (set by addLevelAttributes before
        // this runs). create() maps the scope to a column from this, NOT by re-finding a
        // node with the same operator name (which collides when two groups share an op).
        level: node.level,
        connectorExpanded: !!node.connectorExpanded,
        startRow: expressions.length,
        endRow: expressions.length,
        not: node.not || false
      };
      operatorScopes.push(scope);

      // Process children
      if (node.children) {
        for (const child of node.children) {
          this.collectExpressionsAndOperators(child, expressions, operators, operatorScopes);
        }
      }

      scope.endRow = Math.max(scope.startRow, expressions.length - 1);
    }

    return { expressions, operators, operatorScopes };
  },

  countExpressionNodes(node, count = 0) {
    if (!node) return 0;
    if (node.type === "Expression") count++;
    if (node.children) for (const child of node.children) count = this.countExpressionNodes(child, count);
    return count;
  },

  findOperatorNode(node, targetOperator) {
    if (!node) return null;
    if (node.operator === targetOperator) return node;
    if (node.type === "LogicalExpression" && node.children) {
      for (const child of node.children) {
        const result = this.findOperatorNode(child, targetOperator);
        if (result) return result;
      }
    }
    return null;
  },

  // Width of a grouping column (col >= 4): the thin SUBGROUP_WIDTH for the empty
  // sub-group drag slot, otherwise the width from its consolidated metadata, else
  // LOGOP_WIDTH. Centralized so every width-computation site stays in sync.
  logopColWidth(col) {
    if (col === this.subgroupCol && this.subgroupColEmpty) return this.SUBGROUP_WIDTH;
    const colKey = `c${col}`;
    for (const key in this.metadata) {
      if (key.startsWith(colKey) && this.metadata[key].logop === 2 && this.metadata[key].width) {
        return this.metadata[key].width;
      }
    }
    return this.LOGOP_WIDTH;
  },

  getKnownCellWidths(cols) {
    let knownWidths = [];
    for (let col = cols - 1; col >= 0; col--) {
      const colKey = `c${col}`;
      // Use metadata width if present, else LOGOP_WIDTH
      if (this.metadata[colKey]?.width || col >= 4) {
        if (col >= 4) {
          knownWidths.push(this.logopColWidth(col));
        } else knownWidths.push(this.metadata[colKey].width);
      }
    }
    return knownWidths;
  },

  // Up to 200 distinct values of a field: from its table when it is a column,
  // from the results when it is one of theirs. Only rows this viewer may read.
  async valuesOf(field) {
    const name = part.field(field), { tableNames } = this.getQueryTables();
    let values;
    if (name) {
      const table = name.alias || findTableForColumn(name.name, tableNames);
      if (table) values = await part.values(table, name.name);
      values ||= griddata.map(row => row[name.name]);
    }
    return [...new Set(values || [])].filter(v => v != null && v !== '').sort((a, b) => a < b ? -1 : a > b ? 1 : 0).slice(0, 200)
      .map(v => ({ value: String(v), sql: typeof v === 'number' ? String(v) : "'" + String(v).replaceAll("'", "''") + "'" }));
  },

  // Extract the tables and columns of the current query (used to populate the field
  // combobox and to detect when a field is actually a joined table — see EXISTS rows).
  // Returns { fromTable, tableNames, joinTables, allColumns }. `joinTables` are the
  // tables other than the FROM table; selecting one as a field turns the row into an
  // "<Table> EXISTS" row that switches that join to INNER (see ui.js walktree).
  getQueryTables() {
    const core = part.core();
    const tableNames = core?.from ? [core.from,...core.joins].map(t => t.alias).filter(Boolean) : [];
    const multi = tableNames.length > 1;
    // A full outer join keeps unmatched rows of both tables, so neither can
    // be made to exist.
    const full = (core?.joins || []).filter(j => /^FULL/.test(j.type)).map(j => j.alias);
    return {
      fromTable: tableNames[0] || '',
      tableNames,
      joinTables: tableNames.slice(1).filter(t => !full.includes(t)),
      allColumns: tableNames.flatMap(t => part.columns(t).map(c => multi ? `${statement.quote(t)}.${statement.quote(c)}` : statement.quote(c))).sort()
    };
  },

  // Event handlers
  handleCellClick(event) {
    // Event target should be the rect element directly
    const cell = event.target;
    if (cell.tagName !== 'rect') {

      return;
    }

    const cellId = cell.getAttribute('data-id');
    if (!cellId) {

      return;
    }
    const colKey = cellId.split('r')[0];
    const rowKey = `r${cellId.split('r')[1]}`;
    const row = parseInt(cellId.split('r')[1]);

    // Check if cell has logop attribute
    let logopValue = null;
    let currentLabel = '';
    let metadataKey = null;
    let consolidatedCells = null;
    let isMiddleCell = false;

    // First check if this cell is part of a consolidated group
    for (const key in this.metadata) {
      const cellIds = key.split(',');
      if (cellIds.includes(cellId)) {
        if (this.metadata[key].consolidated) {
          consolidatedCells = cellIds;
          if (this.metadata[key].logop !== undefined) {
            logopValue = this.metadata[key].logop;
            currentLabel = this.metadata[key].label || '';
            metadataKey = key;
            // Check if this is the middle cell of the group
            const cellIndex = cellIds.indexOf(cellId);
            isMiddleCell = cellIndex === Math.floor(cellIds.length / 2);
          }
          break;
        }
      }
    }

    // If not part of a consolidated group, check for cell-specific metadata
    if (!consolidatedCells) {
      for (const key in this.metadata) {
        const cellIds = key.split(',');
        if (cellIds.includes(cellId)) {
          if (this.metadata[key].logop !== undefined) {
            logopValue = this.metadata[key].logop;
            currentLabel = this.metadata[key].label || '';
            metadataKey = key;
            break;
          }
        }
      }
    }

    // If no cell-specific logop found, check column-level metadata
    if (logopValue === null && this.metadata[colKey] && this.metadata[colKey].logop !== undefined) {
      logopValue = this.metadata[colKey].logop;
      currentLabel = this.metadata[colKey].label || '';
      metadataKey = colKey;
    }

    // Handle label toggling if logop is present
    if (logopValue !== null) {
      let newLabel = '';
      // Push a new grouping label into the DOM (the consolidated group's middle cell —
      // where create() draws the label) BEFORE regenerating. regenerateAST() reads the
      // root operator from the DOM "so a just-toggled AND/OR/NOT is picked up", so the
      // conjunction-cycle paths must update the DOM (like the NOT path does) or the
      // operator never actually advances past the first click.
      const setGroupLabelDOM = (label) => {
        let target = cell;
        if (consolidatedCells && consolidatedCells.length) {
          const midId = consolidatedCells[Math.floor(consolidatedCells.length / 2)];
          target = document.querySelector(`rect[data-id="${midId}"]`) || cell;
        }
        const t = target && target.nextElementSibling;
        if (t && t.tagName === 'text') t.textContent = label;
      };

      // Subgroups (to the right of the root) cycle independently of the root.
      if (logopValue === 2) {
        let maxGroupCol = -1;
        for (const k in this.metadata) {
          if (this.metadata[k] && this.metadata[k].consolidated) {
            for (const cid of k.split(',')) {
              const mm = cid.match(/^c(\d+)r/);
              if (mm) maxGroupCol = Math.max(maxGroupCol, parseInt(mm[1], 10));
            }
          }
        }
        const cm = cellId.match(/^c(\d+)r/);
        const clickedCol = cm ? parseInt(cm[1], 10) : -1;
        if (clickedCol >= 0 && clickedCol < maxGroupCol) {
          const labels = ['&', 'AND', 'OR', '!AND', '!OR'];
          const label = currentLabel.replace('\n', ' ').trim();
          const next = labels[(labels.indexOf(label) + 1) % labels.length];
          if (metadataKey) {
            this.metadata[metadataKey].label = next;
            this.metadata[metadataKey].width = next === '&'
              ? this.CONTRACTED_LOGOP_WIDTH : this.LOGOP_WIDTH;
            setGroupLabelDOM(next);
          }
          this.regenerateAST();
          return;
        }
      }

      // Handle contractedLogop first
      if (logopValue === 2 && this.contractedLogop && currentLabel === '&') {
        // Expand to AND, widen column
        newLabel = 'AND';
        this.contractedLogop = false;
        // Update all relevant metadata entries for this logop group
        if (metadataKey) {
          this.metadata[metadataKey].label = newLabel;
          this.metadata[metadataKey].width = this.LOGOP_WIDTH;
        }
        // Re-render grid
        setGroupLabelDOM(newLabel);
        this.regenerateAST();
        return;
      }
      // Toggle between "AND", "OR", "!AND", "!OR", then contract to '&'
      if (logopValue === 2 && !this.contractedLogop) {
        const labels = ["AND", "OR", "!AND", "!OR", "&"];
        let currentIndex = labels.indexOf(currentLabel.replace('\n', ' '));
        if (currentIndex === -1) currentIndex = 0;
        let nextIndex = (currentIndex + 1) % labels.length;
        newLabel = labels[nextIndex];
        if (newLabel === "&") {
          // Contract back to '&' and narrow width
          this.contractedLogop = true;
          if (metadataKey) {
            this.metadata[metadataKey].label = newLabel;
            this.metadata[metadataKey].width = this.CONTRACTED_LOGOP_WIDTH;
          }
          setGroupLabelDOM(newLabel);
          this.regenerateAST();
          return;
        } else {
          // Normal toggle logic
          if (metadataKey) {
            this.metadata[metadataKey].label = newLabel;
            this.metadata[metadataKey].width = this.LOGOP_WIDTH;
          }
          setGroupLabelDOM(newLabel);
          this.regenerateAST();
          return;
        }
      }

      if (logopValue === 1) {
        // Toggle between "NOT" and ""
        newLabel = currentLabel === "NOT" ? "" : "NOT";
        // Update the label in the metadata
        if (metadataKey) {
          this.metadata[metadataKey].label = newLabel;
        }
        // Update the display text so regenerateAST can read the updated value
        if (!consolidatedCells || isMiddleCell) {
          const text = cell.nextElementSibling;
          if (text && text.tagName === 'text') {
            text.textContent = newLabel;
          }
        }
        // Regenerate AST to update the SQL and execute query
        this.regenerateAST();
        return;
      } else if (logopValue === 2) {
        // Toggle between "AND", "OR", "NOT AND", and "NOT OR"
        const labels = ["AND", "OR", "!AND", "!OR"];
        const currentIndex = labels.indexOf(currentLabel.replace('\n', ' '));
        newLabel = labels[(currentIndex + 1) % labels.length];
      }

      // Update the label in the metadata
      if (metadataKey) {
        this.metadata[metadataKey].label = newLabel;

        // Only update the display if this is the middle cell of a consolidated group
        // or if it's not part of a consolidated group
        if (!consolidatedCells || isMiddleCell) {
          const text = cell.nextElementSibling;
          if (text && text.tagName === 'text') {
            text.textContent = newLabel;
          }
        }
      }
      // Re-run so the SQL/Data update immediately. This path handles a SUB-GROUP operator
      // cycled while the grid is in contracted mode (the root shows '&'); without this the
      // nested conjunction changed visually but the query never regenerated.
      if (logopValue === 2) this.regenerateAST();
      return; // Exit after handling label toggle
    }

    // Check if cell is editable
    let isEditable = false;

    // Check for cell-specific metadata
    for (const key in this.metadata) {
      const cellIds = key.split(',');
      if (cellIds.includes(cellId) && this.metadata[key].editable === true) {
        isEditable = true;
        break;
      } else if (key === colKey && this.metadata[key].editable === true) {
        isEditable = true;
        break;
      }
    }

    if (isEditable) {
      const text = cell.nextElementSibling;
      if (!text || text.tagName !== 'text') return;
      const currentText = text.textContent;

      const col = Number(colKey.slice(1));
      const textOf = c => document.querySelector(`rect[data-id="c${c}${rowKey}"]`)?.nextElementSibling;
      const fieldText = textOf(2), opText = textOf(1), valueText = textOf(0);
      const operator = opText?.textContent.trim() || '', field = fieldText?.textContent.trim() || '';
      const exists = valueText?.textContent.trim() === 'Exists' && !operator;
      // An "<Table> Exists" row has no operator and a fixed value. Change its
      // field to turn it back into a condition.
      if (col < 2 && exists) return;
      const show = (node, value) => { node.textContent = value; node.style.visibility = ''; };
      const finish = () => { text.style.display = ''; this.regenerateAST(); };
      const cancel = () => { text.style.display = ''; restoreControl(document.getElementById('where')); };

      if (col === 1) {
        openOperator(cell, operator, chosen => {
          if (chosen === null) return cancel();
          show(opText, chosen);
          show(valueText, valueForOperator(field, chosen, valueText.textContent.trim()));
          finish();
        });
      } else if (col === 2) {
        // Columns of the query's tables, after the joined tables. Picking a
        // table makes an "<Table> Exists" row, whose join turns INNER.
        const { joinTables, allColumns } = this.getQueryTables();
        const options = joinTables.map(value => ({ value, isTable: true })).concat(allColumns.map(value => ({ value })));
        // A row with a field but no operator holds a whole condition, such as
        // EXISTS (...), and must stay without one.
        const whole = !!field && !operator && !exists;
        openCombo(cell, currentText.trim(), options, { label: messages.field, commit: chosen => {
          if (chosen === null || chosen === currentText.trim()) return cancel();
          if (chosen) show(text, chosen);
          if (joinTables.includes(chosen)) {
            show(valueText, 'Exists');
            show(opText, '');
          } else if (chosen) {
            if (exists) show(valueText, '');
            if (!operator && !whole) show(opText, '=');
          }
          finish();
        } });
      } else {
        // The field's distinct values, read from the rows this viewer may
        // read. A click completes the row. Ctrl-click takes several, which
        // become IN (…) when Ctrl is released.
        const none = ['', '=', '<>', '!='].includes(operator) ? [{ value: '(None)' }] : [];
        const picked = new Map();
        const start = operator === 'BETWEEN' && valueText.textContent.includes(' AND ') ? '' : currentText.trim();
        const combo = openCombo(cell, start, none, { label: messages.criteria, open: true, picked,
          pick: (option, several) => {
            if (operator === 'BETWEEN') {
              const first = combo.input.value.match(/^(.*?)\s+AND\s*$/i)?.[1];
              if (first) return combo.finish(first + ' AND ' + option.sql);
              combo.input.value = option.sql + ' AND ';
              return combo.list();
            }
            if (!several || option.value === '(None)') return combo.finish(option.sql ?? option.value, option);
            if (!picked.delete(option.value)) picked.set(option.value, option.sql);
            combo.input.value = [...picked.keys()].join(', ');
            combo.list('');
          },
          commit: (chosen, option) => {
            if (chosen === null) return cancel();
            if (picked.size) {
              show(text, '(' + [...picked.values()].join(', ') + ')');
              show(opText, 'IN');
            } else if (chosen === currentText.trim() && !option) return cancel();
            else if (chosen || start) {
              // A value for a row left without an operator is an equality.
              const op = operator || '=';
              show(opText, op);
              show(text, option?.sql ? plainValue(option.sql, op) : option ? option.value : typedValue(field, op, chosen));
            }
            finish();
          } });
        this.valuesOf(field).then(values => combo.options(none.concat(values)));
      }
      text.style.display = 'none';
      return; // Exit after handling edit
    }

    // Check if cell is selectable
    let isSelectable = false;

    // Check for cell-specific metadata
    for (const key in this.metadata) {
      const cellIds = key.split(',');
      if (cellIds.includes(cellId) && this.metadata[key].selectable === true) {
        isSelectable = true;
        break;
      } else if (key === colKey && this.metadata[key].selectable === true) {
        isSelectable = true;
        break;
      }
    }

    // Only handle selection if cell is selectable
    if (isSelectable && !this.isDragging) {
      // Handle cell selection
      if (event.shiftKey) {
        // Toggle selection
        if (this.selectedCells.has(cellId)) {
          this.selectedCells.delete(cellId);
          cell.classList.remove('selected');
        } else {
          this.selectedCells.add(cellId);
          cell.classList.add('selected');
        }
      } else {
        // Clear all selections and select only this cell
        this.selectedCells.forEach(id => {
          const prevCell = document.querySelector(`rect[data-id="${id}"]`);
          if (prevCell) prevCell.classList.remove('selected');
        });
        this.selectedCells.clear();
        this.selectedCells.add(cellId);
        cell.classList.add('selected');
      }
    }
  },

  handleMouseDown(event) {
    // Event target should be the rect element directly
    const cell = event.target;
    if (cell.tagName !== 'rect') {
      return;
    }
    const cellId = cell.getAttribute('data-id');
    if (!cellId) {
      return;
    }
    const colKey = cellId.split('r')[0];

    // Check if cell is selectable
    let isSelectable = false;

    // Check for cell-specific metadata
    for (const key in this.metadata) {
      const cellIds = key.split(',');
      if (cellIds.includes(cellId) && this.metadata[key].selectable === true) {
        isSelectable = true;
        break;
      } else if (key === colKey && this.metadata[key].selectable === true) {
        isSelectable = true;
        break;
      }
    }

    // Only start dragging if cell is selectable
    if (isSelectable) {
      this.isDragging = true;
      this.startCell = cellId;

    // Clear previous selection if not holding shift
    if (!event.shiftKey) {
      this.selectedCells.forEach(id => {
        const prevCell = document.querySelector(`rect[data-id="${id}"]`);
        if (prevCell) prevCell.classList.remove('selected');
      });
      this.selectedCells.clear();
    }

      // Add initial cell to selection
      this.selectedCells.add(cellId);
      cell.classList.add('selected');
    }
  },

  handleMouseMove(event) {
    if (!this.isDragging) return;

    // Get the cell under the mouse
    const elements = document.elementsFromPoint(event.clientX, event.clientY);
    const cell = elements.find(el => el.tagName === 'rect' && el.getAttribute('data-id'));
    if (!cell) return;

    const currentCellId = cell.getAttribute('data-id');

    // Get start and current cell coordinates
    const [startCol, startRow] = this.startCell.replace('c', '').split('r').map(Number);
    const [currentCol, currentRow] = currentCellId.replace('c', '').split('r').map(Number);

    // Calculate selection rectangle
    const minCol = Math.min(startCol, currentCol);
    const maxCol = Math.max(startCol, currentCol);
    const minRow = Math.min(startRow, currentRow);
    const maxRow = Math.max(startRow, currentRow);

    // Clear previous selection if not holding shift
    if (!event.shiftKey) {
      this.selectedCells.forEach(id => {
        const prevCell = document.querySelector(`rect[data-id="${id}"]`);
        if (prevCell) prevCell.classList.remove('selected');
      });
      this.selectedCells.clear();
    }

    // Select all cells in the rectangle that are selectable
    for (let col = minCol; col <= maxCol; col++) {
      for (let row = minRow; row <= maxRow; row++) {
        const cellId = `c${col}r${row}`;
        const colKey = `c${col}`;

        // Check if cell is selectable
        let isSelectable = false;
        for (const key in this.metadata) {
          const cellIds = key.split(',');
          if (cellIds.includes(cellId) && this.metadata[key].selectable === true) {
            isSelectable = true;
            break;
          } else if (key === colKey && this.metadata[key].selectable === true) {
            isSelectable = true;
            break;
          }
        }

        if (isSelectable) {
          const cell = document.querySelector(`rect[data-id="${cellId}"]`);
          if (cell) {
            this.selectedCells.add(cellId);
            cell.classList.add('selected');
          }
        }
      }
    }
  },

  // Clear the drag selection highlight + state.
  clearSelection() {
    this.selectedCells.forEach(id => {
      const c = document.querySelector(`rect[data-id="${id}"]`);
      if (c) c.classList.remove('selected');
    });
    this.selectedCells.clear();
  },

  handleMouseUp(event) {
    const wasDragging = this.isDragging;
    this.isDragging = false;
    const dragStart = this.startCell;
    this.startCell = null;
    if (!wasDragging || this.subgroupCol < 0) { if (wasDragging) this.clearSelection(); return; }

    // Gather the selected rows IN the sub-group column (display row indices).
    const sc = Number((dragStart || '').match(/^c(\d+)r/)?.[1]);
    if (!Number.isInteger(sc) || sc < 4) { this.clearSelection(); return; }
    const rows = [];
    this.selectedCells.forEach(id => {
      const m = id.match(/^c(\d+)r(\d+)$/);
      if (m && parseInt(m[1], 10) === sc) rows.push(parseInt(m[2], 10));
    });
    this.clearSelection();
    if (rows.length < 2) return; // a sub-group needs at least two rows
    rows.sort((a, b) => a - b);

    const E = Array.isArray(this.existsTables) ? this.existsTables.length : 0;
    const startCond = rows[0] - E;
    const endCond = rows[rows.length - 1] - E;
    if (startCond < 0 || endCond <= startCond) return;

    // Rebuild the AST = current leaves + existing sub-groups + the new OR group.
    const { existsTables, condExprs, added } = this.readGridConditions(E);
    this.existsTables = existsTables;
    const condN = condExprs.length;
    const scopes = this.readGroupingScopes(E);
    let rootOp = 'AND', rootNot = false;
    const subGroups = [];
    for (const s of scopes) {
      if (s.startCond === 0 && s.endCond === condN - 1) { rootOp = s.op; rootNot = s.not; }
      else if (s.endCond > s.startCond) subGroups.push({ start: s.startCond, end: s.endCond, op: s.op, not: s.not, connectorExpanded: s.connectorExpanded });
    }
    // Ranges may nest or be disjoint, but cannot cross or duplicate.
    const invalid = subGroups.some(g =>
      (startCond === g.start && endCond === g.end) ||
      (startCond < g.start && g.start <= endCond && endCond < g.end) ||
      (g.start < startCond && startCond <= g.end && g.end < endCond));
    if (invalid || rows.length !== endCond - startCond + 1 ||
        endCond >= condN || (startCond === 0 && endCond === condN - 1)) return;
    // The selected column must place the group between its ancestors and children.
    if (sc >= Math.max(...scopes.map(s => s.col))) return;
    if (scopes.some(s => s.startCond <= endCond && s.endCond >= startCond &&
        !(s.startCond <= startCond && s.endCond >= endCond && s.col > sc) &&
        !(startCond <= s.startCond && endCond >= s.endCond && sc > s.col))) return;
    subGroups.push({ start: startCond, end: endCond, op: 'AND', not: false });

    const condAst = this.gridTree(condExprs, added, subGroups, rootOp, rootNot);
    this.create(condAst);
    runQuery();
  },

  // Remove a single criteria row by its display index (its far-right "×" button). The
  // top E rows are standalone exists rows (removed from `existsTables`); rows below are
  // condition rows.
  removeRow(rowIndex) {
    const existsTables = Array.isArray(this.existsTables) ? this.existsTables : [];
    const E = existsTables.length;
    if (rowIndex < 0) return;

    if (rowIndex < E) {
      existsTables.splice(rowIndex, 1);
      this.existsTables = existsTables;
      this.create(this.ast || {});
      runQuery();
      return;
    }

    // Take out the one condition: other groups keep their operators and NOT.
    let row = E;
    this.create(this.pruneAST(this.ast, () => row++ !== rowIndex));
    runQuery();
  },

  // Keep the conditions that keep(leaf) accepts, asked in row order. A group
  // left with one member becomes that member, and its NOT passes to it.
  pruneAST(ast, keep) {
    const prune = (node) => {
      if (node.type !== 'LogicalExpression') return keep(node) ? node : null;
      const children = (node.children || []).map(prune).filter(Boolean);
      if (children.length > 1) return { ...node, children };
      if (!children.length) return null;
      return node.not ? { ...children[0], not: !children[0].not } : children[0];
    };
    return (ast && ast.type && prune(ast)) || {};
  },

  // Read the condition leaves (and standalone "<Table> Exists" rows) from the grid DOM,
  // in row order. Returns { existsTables, condExprs } (condExprs are leaf descriptors,
  // each `{ right, operator, left, not }`). The bottom placeholder row is skipped.
  // condExprs has one entry for each condition row below the first E rows, so the
  // grouping scopes still line up: a row that is blank or now names a table is a
  // `blank` leaf, which pruneAST removes. `added` holds conditions typed into an
  // exists row.
  readGridConditions(E) {
    const gridRows = document.querySelectorAll('rect[data-id^="c0r"]').length;
    const joinTables = (typeof this.getQueryTables === 'function') ? (this.getQueryTables().joinTables || []) : [];
    const rowsToProcess = gridRows > 0 ? gridRows - 1 : 0;
    const existsTables = [];
    const notExistsTables = [];
    const condExprs = [], added = [];
    const blank = { blank: true, left: { type: 'Identifier', name: '' }, right: { type: 'Literal', value: '' } };
    for (let row = 0; row < rowsToProcess; row++) {
      const rightCell = document.querySelector(`rect[data-id="c0r${row}"]`);
      const opCell = document.querySelector(`rect[data-id="c1r${row}"]`);
      const leftCell = document.querySelector(`rect[data-id="c2r${row}"]`);
      const notCell = document.querySelector(`rect[data-id="c3r${row}"]`);
      if (!(rightCell && opCell && leftCell)) continue;

      const rightText = rightCell.nextElementSibling?.textContent || '';
      const opText = opCell.nextElementSibling?.textContent || '';
      const leftText = (leftCell.nextElementSibling?.textContent || '').trim();
      const notText = notCell ? (notCell.nextElementSibling?.textContent || '') : '';
      if (!leftText || leftText === 'Add criteria here') {
        if (row >= E) condExprs.push(blank);
        continue;
      }

      if (joinTables.indexOf(leftText) >= 0) {
        if (existsTables.indexOf(leftText) < 0) existsTables.push(leftText); // standalone exists row
        if (notText === 'NOT') notExistsTables.push(leftText);
        if (row >= E) condExprs.push(blank);
      } else {
        (row >= E ? condExprs : added).push({
          right: { type: 'Literal', value: rightText },
          operator: opText || (/^[\w.]+$/.test(leftText) ? '=' : ''),
          left: { type: 'Identifier', name: leftText },
          not: notText === 'NOT'
        });
      }
    }
    this.notExistsTables = notExistsTables;
    return { existsTables, condExprs, added };
  },

  // Build the tree from the grid's rows and groups, without its blank rows.
  gridTree(condExprs, added, subGroups, rootOp, rootNot) {
    let ast = this.pruneAST(this.buildConditionAST(condExprs, subGroups, rootOp, rootNot), leaf => !leaf.blank);
    if (added.length) {
      const first = added.map(e => ({ type: 'Expression', ...e }));
      const rest = !ast.type ? [] : ast.type === 'LogicalExpression' && ast.operator === 'AND' && !ast.not ? ast.children : [ast];
      ast = first.length + rest.length === 1 ? first[0] : { type: 'LogicalExpression', operator: 'AND', not: false, children: [...first, ...rest] };
    }
    return ast;
  },

  // Read the AND/OR grouping scopes currently in this.metadata (the consolidated cells),
  // mapped to CONDITION-row indices (0-based; the top E "exists" rows are excluded).
  // Returns [{ startCond, endCond, op, not, col }] sorted by column DESCENDING (so the
  // root — the all-spanning, highest-column group — comes first).
  readGroupingScopes(E) {
    const scopes = [];
    for (const key in this.metadata) {
      const md = this.metadata[key];
      if (!md || md.consolidated !== true || md.logop !== 2) continue;
      let col = null; const rows = [];
      for (const cid of key.split(',')) {
        const m = cid.match(/^c(\d+)r(\d+)$/);
        if (!m) continue;
        col = parseInt(m[1], 10);
        rows.push(parseInt(m[2], 10));
      }
      if (col === null || !rows.length) continue;
      rows.sort((a, b) => a - b);
      const startCond = rows[0] - E, endCond = rows[rows.length - 1] - E;
      if (startCond < 0) continue;
      let label = String(md.label || '').replace('\n', ' ').trim();
      const not = label.charAt(0) === '!';
      let op = not ? label.slice(1) : label;
      if (op === '&' || op === '') op = 'AND';
      scopes.push({ startCond, endCond, op, not, col, connectorExpanded: label !== '&' });
    }
    scopes.sort((a, b) => b.col - a.col);
    return scopes;
  },

  // Build the condition AST from leaf descriptors + sub-group ranges. The root is a flat
  // multi-child LogicalExpression; each sub-group range (a proper subset of the rows,
  // contiguous, 2+ rows) becomes a nested multi-child LogicalExpression. `subGroups` are
  // `{ start, end, op, not }` in condition-row indices.
  buildConditionAST(leaves, subGroups, rootOp, rootNot) {
    const toNode = (e) => ({ type: 'Expression', operator: e.operator, left: e.left, right: e.right, not: e.not || false, ...(e.blank && { blank: true }) });
    if (!leaves.length) return {};
    const groups = (subGroups || [])
      .filter(g => g.start >= 0 && g.end < leaves.length && g.end > g.start)
      .sort((a, b) => a.start - b.start || b.end - a.end);
    const buildRange = (start, end, candidates) => {
      const children = [];
      for (let i = start; i <= end;) {
        const g = candidates.find(gr => gr.start === i && gr.end <= end);
        if (!g) { children.push(toNode(leaves[i++])); continue; }
        const nested = candidates.filter(gr => gr !== g && gr.start >= g.start &&
          gr.end <= g.end && (gr.start > g.start || gr.end < g.end));
        children.push({ type: 'LogicalExpression', operator: g.op || 'AND', not: !!g.not, connectorExpanded: !!g.connectorExpanded,
          children: buildRange(g.start, g.end, nested) });
        i = g.end + 1;
      }
      return children;
    };
    const children = buildRange(0, leaves.length - 1, groups);
    if (children.length === 1) {
      // A single child makes the root operator meaningless: return the child directly (a
      // lone sub-group keeps its own operator; a lone leaf is just that condition).
      if (rootNot && children[0].type === 'LogicalExpression') children[0].not = true;
      return children[0];
    }
    return { type: 'LogicalExpression', operator: rootOp || 'AND', not: rootNot || false, children };
  },

  // Function to regenerate AST (condition tree) + the exists list from the grid state.
  // The leaves come from the DOM; the AND/OR grouping (root operator + any drag-created
  // sub-groups) is read from the current metadata so nesting survives a regenerate.
  regenerateAST() {
    const E_before = Array.isArray(this.existsTables) ? this.existsTables.length : 0;
    const { existsTables, condExprs, added } = this.readGridConditions(E_before);
    const scopes = this.readGroupingScopes(E_before);
    const condN = condExprs.length;
    let rootOp = 'AND', rootNot = false;
    const subGroups = [];
    for (const s of scopes) {
      if (s.startCond === 0 && s.endCond === condN - 1) {
        // The group spanning every condition row is the root operator (outermost wins —
        // scopes are sorted highest-column first).
        rootOp = s.op; rootNot = s.not;
      } else if (s.endCond > s.startCond) {
        subGroups.push({ start: s.startCond, end: s.endCond, op: s.op, not: s.not, connectorExpanded: s.connectorExpanded });
      }
    }
    this.existsTables = existsTables;

    const condAst = this.gridTree(condExprs, added, subGroups, rootOp, rootNot);
    this.create(condAst);
    runQuery();
  }
};
// The editors that open over a cell. They sit in <body>, so they close when
// the query editor does.
function placed(node, cell, height) {
  const at = cell.getBoundingClientRect(), width = Math.max(at.width - 4, height ? 160 : 60);
  Object.assign(node.style, { position: 'absolute', width: width + 'px', height: '24px',
    left: Math.max(2, Math.min(at.left + 2, innerWidth - width - 4)) + scrollX + 'px', top: at.top + (at.height - 24) / 2 + scrollY + 'px' });
  document.body.append(node);
}
const OPERATORS = ['=', '<>', '!=', '<', '>', '<=', '>=', 'LIKE', 'IN', 'BETWEEN', 'IS'];
function openOperator(cell, value, commit) {
  const select = document.createElement('select');
  select.className = 'criteria-editor criteria-operator';
  select.setAttribute('aria-label', messages.operator);
  for (const op of [...(value ? [] : ['']), ...OPERATORS]) select.append(option(op, op, op === value));
  placed(select, cell);
  let done = false;
  const finish = chosen => {
    if (done) return;
    done = true;
    select.remove();
    if (!signal.aborted) commit(chosen);
  };
  // Choosing with the arrow keys changes the value at once in some browsers,
  // so the choice counts when the list is left.
  select.addEventListener('blur', () => finish(select.value && select.value !== value ? select.value : null));
  select.addEventListener('change', () => { if (!select.dataset.keys) finish(select.value); });
  select.addEventListener('keydown', e => {
    if (e.key === 'Escape') finish(null);
    else if (e.key === 'Enter') { e.preventDefault(); finish(select.value && select.value !== value ? select.value : null); }
    else select.dataset.keys = '1';
  });
  select.addEventListener('mousedown', () => { delete select.dataset.keys; });
  signal.addEventListener('abort', () => finish(null), { once: true });
  select.focus();
}
// A free-form input with a list to pick from. The caret, typing or Down opens
// the list. commit gets the text once, or null after Escape.
let combos = 0;
function openCombo(cell, value, choices, { label, placeholder = '', open = false, picked = new Map(), pick, commit }) {
  const wrap = document.createElement('div'), input = document.createElement('input');
  const caret = document.createElement('div'), list = document.createElement('div');
  wrap.className = 'criteria-combo';
  input.className = 'criteria-editor';
  input.value = value;
  input.placeholder = placeholder;
  input.autocomplete = 'off';
  caret.className = 'criteria-combo-caret';
  caret.textContent = '▾';
  list.className = 'criteria-combo-list';
  list.id = 'criteria-list-' + ++combos;
  list.setAttribute('role', 'listbox');
  list.setAttribute('aria-label', label);
  for (const [k, v] of Object.entries({ role: 'combobox', 'aria-label': label, 'aria-expanded': 'false', 'aria-controls': list.id, 'aria-autocomplete': 'list' })) input.setAttribute(k, v);
  wrap.append(input, caret);
  placed(wrap, cell, true);
  document.body.append(list);
  let done = false, active = -1, shown = [], filter = '';
  const close = () => {
    list.style.display = 'none';
    input.setAttribute('aria-expanded', 'false');
    input.removeAttribute('aria-activedescendant');
    active = -1;
  };
  function draw(text = filter) {
    filter = text;
    shown = choices.filter(o => o.value.toLowerCase().includes(text.toLowerCase()));
    if (!shown.length || done) return close();
    list.replaceChildren(...shown.map((o, i) => {
      const item = document.createElement('div');
      item.className = 'criteria-combo-item' + (o.isTable ? ' is-table' : '') + (picked.has(o.value) ? ' picked' : '') + (i === active ? ' active' : '');
      item.id = list.id + '-' + i;
      item.setAttribute('role', 'option');
      item.setAttribute('aria-selected', String(picked.has(o.value) || i === active));
      item.textContent = o.value;
      // mousedown, not click, so it comes before the input's blur.
      item.addEventListener('mousedown', e => { e.preventDefault(); choose(o, e.ctrlKey || e.metaKey || held); });
      return item;
    }));
    list.style.display = 'block';
    input.setAttribute('aria-expanded', 'true');
    const at = wrap.getBoundingClientRect(), below = innerHeight - at.bottom - 6, above = at.top - 6;
    list.style.maxHeight = Math.min(220, Math.max(below, above)) + 'px';
    const up = list.offsetHeight > below && above > below;
    Object.assign(list.style, { left: at.left + scrollX + 'px', width: at.width + 'px', top: (up ? at.top - list.offsetHeight : at.bottom) + scrollY + 'px' });
    if (active < 0) return input.removeAttribute('aria-activedescendant');
    input.setAttribute('aria-activedescendant', list.id + '-' + active);
    list.children[active]?.scrollIntoView({ block: 'nearest' });
  }
  const choose = (o, several) => pick ? pick(o, several) : finish(o.value, o);
  let held = false;
  const keys = e => {
    if (e.key !== 'Control' && e.key !== 'Meta') return;
    held = e.type === 'keydown';
    if (!held && picked.size) finish(input.value);
  };
  function finish(text, chosen) {
    if (done) return;
    done = true;
    for (const type of ['keydown', 'keyup']) document.removeEventListener(type, keys);
    wrap.remove();
    list.remove();
    if (!signal.aborted) commit(text === null ? null : text.trim(), chosen);
  }
  for (const type of ['keydown', 'keyup']) document.addEventListener(type, keys, { signal });
  caret.addEventListener('mousedown', e => {
    e.preventDefault();
    if (list.style.display === 'none') draw(''); else close();
    input.focus();
  });
  input.addEventListener('input', () => { active = -1; picked.clear(); draw(input.value); });
  input.addEventListener('keydown', e => {
    if (e.key === 'Enter') {
      e.preventDefault();
      if (active >= 0) choose(shown[active], e.ctrlKey || e.metaKey); else finish(input.value);
    } else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); finish(null); }
    else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      if (list.style.display === 'none') draw('');
      active = (active + (e.key === 'ArrowDown' ? 1 : active < 0 ? 0 : -1) + shown.length) % (shown.length || 1);
      draw();
    }
  });
  input.addEventListener('blur', () => finish(input.value));
  signal.addEventListener('abort', () => finish(null), { once: true });
  close();
  input.focus();
  input.select();
  if (open) draw('');
  return { input, finish, list: draw, options(next) { choices = next; if (!done && (open || list.style.display !== 'none')) draw(); } };
}

// Values as the grid shows them. Text is bare, and quoted when it is written.
const NUMBER = /^-?\d+(\.\d+)?$/;
const quotedText = v => /^'(?:[^']|'')*'$/.test(v);
// A function call, or a column of a table in the query, stands as SQL.
function isExpression(value) {
  const l = statement.tokens(value) || [];
  if (l.length < 3 || !/^[\p{L}_"`[]/u.test(l[0].text)) return false;
  if (l[1].text === '.') return l.length === 3 && part.columns(statement.unquote(l[0].text)).includes(statement.unquote(l[2].text));
  if (l[1].text !== '(' || l[1].start !== l[0].end) return false;
  const after = l[l.findIndex((t, i) => i > 1 && !t.depth) + 1];
  return !after || /^([+\-*/%]|\|\|)$/.test(after.text);
}
const textColumn = field => {
  const f = part.field(field), table = f && (f.alias || findTableForColumn(f.name, criteriagrid.getQueryTables().tableNames));
  return !!table && /^(text|uuid|character|date|time)/.test(part.type(table, f.name));
};
const isSQL = v => quotedText(v) || (v.startsWith('(') && v.endsWith(')')) || isExpression(v);
const literal = (field, v) => isSQL(v) || (NUMBER.test(v) && !textColumn(field)) ? v : "'" + v.replaceAll("'", "''") + "'";
const bounds = v => { const cut = statement.tokens(v) && v.match(/^([\s\S]*?\S)\s+AND\s+(\S[\s\S]*)$/i); return cut ? [cut[1], cut[2]] : null; };
// What a person typed, made to fit the operator.
function typedValue(field, op, value) {
  if (!value || value === '(None)') return value;
  if (op === 'IN') return value.startsWith('(') && value.endsWith(')') ? value : '(' + statement.commas(value).filter(Boolean).map(v => literal(field, v)).join(', ') + ')';
  if (op === 'BETWEEN') return bounds(value)?.map(v => literal(field, v)).join(' AND ') || value;
  if (op === 'IS') return /^(NOT\s+)?(NULL|TRUE|FALSE)$/i.test(value) ? value.toUpperCase() : literal(field, value);
  return NUMBER.test(value) && textColumn(field) ? literal(field, value) : value;
}
// A picked value comes as SQL. The grid shows plain text without its quotes.
function plainValue(sql, op) {
  if (op === 'IN') return '(' + sql + ')';
  if (!quotedText(sql) || op === 'BETWEEN' || op === 'IS') return sql;
  const plain = sql.slice(1, -1).replaceAll("''", "'");
  return plain.trim() !== plain || !plain || NUMBER.test(plain) || /^['"(]/.test(plain) || isExpression(plain) ? sql : plain;
}
// Carries a value over to another operator: lists and ranges keep their first.
function valueForOperator(field, op, value) {
  const equal = ['=', '<>', '!='].includes(op);
  if (value === '(None)') return equal ? value : op === 'IS' ? 'NULL' : '';
  if (op === 'IS' || !value) return typedValue(field, op, value);
  if (/^(NOT\s+)?NULL$/i.test(value)) return equal && !/^NOT/i.test(value) ? '(None)' : '';
  const isList = value.startsWith('(') && value.endsWith(')') && !/^\(\s*(SELECT|WITH)\b/i.test(value);
  const range = bounds(value)?.every(isRaw);
  if ((op === 'IN' && value.startsWith('(')) || (op === 'BETWEEN' && range)) return value;
  const first = isList ? statement.commas(value.slice(1, -1))[0] || '' : range ? bounds(value)[0] : value;
  return op === 'IN' ? '(' + literal(field, first) + ')' : op === 'BETWEEN' ? first : plainValue(first, op);
}
const isRaw = v => isSQL(v) || NUMBER.test(v);
function getSVGObject(attributes) {
	var element;
	for (const [key, value] of Object.entries(attributes)) if (key === 'type') element = document.createElementNS("http://www.w3.org/2000/svg", value);
	for (const [key, value] of Object.entries(attributes)) if (key !== 'type') element.setAttribute(key, value);
	return element;
}
function orderByKey(expr) {
	return String(expr).trim().replace(/^[`"'\[]/, '').replace(/[`"'\]]$/, '').toLowerCase();
}

// Human-friendly label for an ORDER BY expression: unwrap one layer of quoting
// for a quoted identifier (so "Authors_Name" shows plainly), but leave anything
// else — function calls like COUNT(*), qualified names — verbatim.
function orderByDisplay(expr) {
	const t = String(expr).trim();
	const m = t.match(/^"(.*)"$/) || t.match(/^`(.*)`$/) || t.match(/^\[(.*)\]$/);
	return m ? m[1].replace(/""/g, '"') : t;
}

// Parse an ORDER BY clause into [{expr, dir, nulls}] (dir is 'ASC'|'DESC',
// nulls '', 'NULLS FIRST' or 'NULLS LAST').
function parseOrderBy(order) {
	return !order ? [] : statement.commas(order).map(t => {
		const m = t.match(/(?:\s+(ASC|DESC))?(\s+NULLS\s+(?:FIRST|LAST))?$/i);
		return {expr:t.slice(0,m.index).trim(),dir:(m[1] || 'ASC').toUpperCase(),nulls:(m[2] || '').trim().toUpperCase()};
	});
}

// Persistent sort state: an ordered list of { col, dir, expr } where dir is
// 'ASC'|'DESC', `col` is the display/result-column name used to match the data
// grid header, and `expr` is the SQL text emitted into ORDER BY (a quoted
// identifier for grid-click sorts, or the original expression for a sort adopted
// from a loaded query's ORDER BY — so qualified names like Books.Title survive).
// This is re-applied to every regenerated query (tree edits, temp-table queries,
// raw queries) so a column sort survives changes to the underlying query.
var gridSort = [];

// Direction currently applied to a grid column by the grid-click sort (or null).
function columnSortDir(col) {
	const key = orderByKey(col);
	const found = gridSort.find((it) => orderByKey(it.col) === key);
	return found ? found.dir : null;
}
function setColumnSortDir(col, dir, expr) {
	const key = orderByKey(col);
	const it = gridSort.find((x) => orderByKey(x.col) === key);
	if (it) {
		if (it.dir === dir) return;
		it.dir = dir;
	} else {
		gridSort.push({ col, dir, expr: expr || quoteIdent(col) });
	}
	runQuery();
}

// Remove a sort column entirely from the ORDER BY (used by the ORDER BY area's
// per-row "×"). Drops it from the persistent gridSort AND from the SQL box's own
// ORDER BY clause (so a sort adopted from a loaded query's own ORDER BY goes too),
// then re-runs so it disappears from both the grid and the query.
function removeColumnSort(col, expr) {
	const key = orderByKey(col);
	gridSort = gridSort.filter((it) => orderByKey(it.col) !== key);
	runQuery();
}

// Add a new sort term to the ORDER BY (used by the ORDER BY area's "+" combobox),
// defaulting to ASC, then re-run. `col` is the display text (a column name or a
// free-form expression); `expr` is the SQL emitted into ORDER BY — defaults to a
// quoted identifier for a plain column, but the caller passes the raw text for an
// expression (e.g. LENGTH(Title)) so it isn't quoted into an identifier. No-op if
// the term is already sorted.
function addColumnSort(col, expr) {
	if (col == null || String(col).trim() === '') return;
	col = String(col).trim();
	const key = orderByKey(col);
	if (gridSort.some((it) => orderByKey(it.col) === key)) return;
	gridSort.push({ col, dir: 'ASC', expr: expr || quoteIdent(col) });
	runQuery();
}

// Re-render the bottom-right ORDER BY / GROUP BY area from the current SQL box
// (so it tracks tree edits and grid-click sorts, not only hand SQL edits).
function refreshOrderByArea() {
	renderOrderBySVG(part.core());
}

// --- Grouping tab: GROUP BY columns + HAVING conditions ----------------------
// The Grouping tab (#grouping, the second tab of the Criteria Area) edits the
// query's GROUP BY and HAVING. `groupByColumns` is an ordered list of GROUP BY
// expressions/column names; `havingConditions` is an ordered list of
// { field, operator, value } leaf conditions ANDed together into a HAVING clause
// (built with astToWhereClause, exactly like the WHERE builder). Both are appended
// to the query by runQuery and read back by sync.
var groupByColumns = [];
var havingConditions = [];
// While true, runQuery() updates the query/grid but does NOT rebuild the Grouping
// panel — used by in-place edits (field/operator/value/GROUP BY commits) so the
// input the user just left isn't torn out from under the next click. Structural
// changes (add/remove row, reverse-sync) re-render the panel explicitly.
var groupingSuppressRender = false;

// Run the query after an in-place Grouping edit without rebuilding the panel.
async function runGroupingQuery() {
	groupingSuppressRender = true;
	try { await runQuery(); } finally { groupingSuppressRender = false; }
}

// Column choices for the GROUP BY / HAVING comboboxes — the same set the criteria
// grid's field combobox offers (all columns of the query's tables), falling back to
// the current result-set columns.
function groupingColumnChoices() {
	try {
		if (typeof criteriagrid !== 'undefined' && criteriagrid.getQueryTables) {
			const cols = criteriagrid.getQueryTables().allColumns;
			if (cols && cols.length) return cols;
		}
	} catch (e) { /* fall through */ }
	return (griddata && griddata.length) ? Object.keys(griddata[0]) : [];
}

// GROUP BY clause body (comma-separated), or '' when none.
function groupByClause() {
	return groupByColumns.filter((c) => c && c.trim()).join(', ');
}

// Build the HAVING condition AST (a flat AND of the leaf conditions), skipping
// incomplete rows. Returns null when there's nothing to emit.
function havingAST() {
	const leaves = havingConditions
		.filter((c) => c && c.field && c.field.trim())
		.map((c) => ({
			type: 'Expression',
			operator: c.operator.trim(),
			left: { type: 'Identifier', name: c.field.trim() },
			right: { type: 'Literal', value: (c.value != null ? String(c.value) : '') },
			not: false
		}));
	if (leaves.length === 0) return null;
	if (leaves.length === 1) return leaves[0];
	return { type: 'LogicalExpression', operator: 'AND', children: leaves };
}

// HAVING clause body, or '' when none. Reuses astToWhereClause (unqualified, since
// HAVING references aggregates/grouped columns, not table-qualified columns).
function havingClause() {
	const ast = havingAST();
	return ast ? astToWhereClause(ast, null) : '';
}

// Compare two string lists for equality (order-sensitive).
function sameStringList(a, b) {
	if (a.length !== b.length) return false;
	for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
	return true;
}

// Reusable editable column combobox (free-form <input> + caret dropdown of the
// query's columns), reusing the criteria grid's `.criteria-*` styles. `onCommit(value)`
// fires on Enter/blur/pick; the optional `onPick(chosen, input)` overrides what a
// list selection does (defaults to replacing the input value).
function createColumnCombo(value, placeholder, onCommit, onPick) {
	const choices = groupingColumnChoices();
	const wrap = document.createElement('div');
	wrap.className = 'criteria-combo grouping-combo';

	const input = document.createElement('input');
	input.type = 'text';
	input.className = 'criteria-editor';
	input.setAttribute('autocomplete', 'off');
	input.value = value || '';
	if (placeholder) input.placeholder = placeholder;
	wrap.appendChild(input);

	const caret = document.createElement('div');
	caret.className = 'criteria-combo-caret';
	caret.textContent = '▾'; // ▾
	wrap.appendChild(caret);

	const list = document.createElement('div');
	list.className = 'criteria-combo-list';
	list.id = 'criteria-list-' + ++combos;
	list.setAttribute('role', 'listbox');
	list.setAttribute('aria-label', placeholder);
	wrap.appendChild(list);
	for (const [k, v] of Object.entries({ role: 'combobox', 'aria-label': placeholder, 'aria-controls': list.id, 'aria-autocomplete': 'list' })) input.setAttribute(k, v);
	let active = -1;
	const hide = () => {
		list.style.display = 'none';
		active = -1;
		input.setAttribute('aria-expanded', 'false');
		input.removeAttribute('aria-activedescendant');
	};
	hide();
	const pickItem = (c) => {
		if (onPick) {
			// Append-style pick (GROUP BY): accumulate columns and keep the
			// dropdown open; commit happens on blur/Enter.
			onPick(c, input);
			input.focus();
			renderList('');
		} else {
			// Replace-style pick (HAVING field): set and commit immediately.
			input.value = c;
			hide();
			onCommit(input.value);
		}
	};

	const renderList = (filter) => {
		list.replaceChildren();
		const f = (filter || '').toLowerCase();
		const matches = choices.filter((c) => c.toLowerCase().includes(f));
		if (!matches.length) { hide(); return; }
		input.setAttribute('aria-expanded', 'true');
		active = Math.min(active, matches.length - 1);
		if (active < 0) input.removeAttribute('aria-activedescendant');
		else input.setAttribute('aria-activedescendant', list.id + '-' + active);
		matches.forEach((c, i) => {
			const item = document.createElement('div');
			item.className = 'criteria-combo-item' + (i === active ? ' active' : '');
			item.id = list.id + '-' + i;
			item.setAttribute('role', 'option');
			item.setAttribute('aria-selected', String(i === active));
			item.textContent = c;
			// mousedown (not click) so it fires before the input's blur.
			item.addEventListener('mousedown', (e) => {
				e.preventDefault();
				pickItem(c);
			});
			list.appendChild(item);
		});
		list.style.display = 'block';
		list.children[active]?.scrollIntoView({ block: 'nearest' });
	};

	// preventDefault keeps focus on the input so clicking the caret doesn't blur-commit.
	caret.addEventListener('mousedown', (e) => {
		e.preventDefault();
		if (list.style.display === 'none') { renderList(''); input.focus(); }
		else hide();
	});
	let filter = '';
	input.addEventListener('input', () => { active = -1; filter = input.value; renderList(filter); });
	input.addEventListener('keydown', (e) => {
		if (e.key === 'Enter') {
			e.preventDefault();
			if (active >= 0) return pickItem(list.children[active].textContent);
			hide();
			onCommit(input.value);
			input.blur();
		} else if (e.key === 'Escape') {
			if (list.style.display === 'none') input.value = value || '';
			hide();
		} else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			e.preventDefault();
			if (list.style.display === 'none') { active = -1; filter = ''; renderList(''); }
			const n = list.children.length;
			if (!n) return;
			active = (active + (e.key === 'ArrowDown' ? 1 : active < 0 ? 0 : -1) + n) % n;
			renderList(filter);
		}
	});
	input.addEventListener('blur', () => { hide(); onCommit(input.value); });
	return wrap;
}

// Render one HAVING condition row: field combobox | operator | value | ×.
function renderHavingRow(cond, i) {
	const row = document.createElement('div');
	row.className = 'grouping-having-row';

	const fieldCombo = createColumnCombo(cond.field || '', messages.expression, (val) => {
		const v = val.trim();
		if (v === (cond.field || '')) return;
		cond.field = v;
		runGroupingQuery();
	});
	fieldCombo.classList.add('grouping-having-field');
	row.appendChild(fieldCombo);

	const opSel = document.createElement('select');
	opSel.className = 'criteria-editor grouping-having-op';
	[...(cond.operator ? [] : ['']), '=', '<>', '!=', '<', '>', '<=', '>=', 'LIKE', 'IN', 'BETWEEN', 'IS'].forEach((op) => {
		const o = document.createElement('option');
		o.value = op; o.textContent = op;
		if (op === cond.operator) o.selected = true;
		opSel.appendChild(o);
	});
	opSel.addEventListener('change', () => {
		cond.value = valInput.value = valueForOperator(cond.field || '', opSel.value, (cond.value || '').trim());
		cond.operator = opSel.value;
		runGroupingQuery();
	});
	row.appendChild(opSel);

	const valInput = document.createElement('input');
	valInput.type = 'text';
	valInput.className = 'criteria-editor grouping-having-value';
	valInput.value = cond.value || '';
	valInput.placeholder = messages.criteria;
	valInput.setAttribute('aria-label', messages.criteria);
	opSel.setAttribute('aria-label', messages.operator);
	const commitVal = () => { if (valInput.value === (cond.value || '')) return; cond.value = valInput.value = typedValue(cond.field || '', cond.operator || '=', valInput.value.trim()); runGroupingQuery(); };
	valInput.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); commitVal(); valInput.blur(); } });
	valInput.addEventListener('blur', commitVal);
	row.appendChild(valInput);

	const del = document.createElement('span');
	del.className = 'grouping-having-delete';
	del.textContent = '×';
	del.title = messages.remove;
	del.addEventListener('click', () => { havingConditions.splice(i, 1); runQuery(); });
	control(del, 'having' + i, messages.remove);
	row.appendChild(del);

	return row;
}

// Render the Grouping tab: a "Group By" combobox row on top, then the HAVING
// condition rows, then a "+" bar that adds a new HAVING condition (mirrors the
// Criteria Area). Called from runQuery() so it tracks the current query/columns.
function renderGrouping() {
	const panel = document.getElementById('grouping');
	if (!panel) return;
	panel.classList.add('grouping-panel');
	panel.replaceChildren();

	// "Group By" row: label + editable combobox (type column(s)/expression or pick).
	const gbRow = document.createElement('div');
	gbRow.className = 'grouping-gb-row';
	const gbLabel = document.createElement('span');
	gbLabel.className = 'grouping-gb-label';
	gbLabel.textContent = messages.groupBy;
	gbRow.appendChild(gbLabel);
	const gbCombo = createColumnCombo(
		groupByColumns.join(', '),
		messages.groupColumns,
		(val) => {
			const cols = val.trim() ? statement.commas(val).filter(Boolean) : [];
			if (sameStringList(cols, groupByColumns)) return;
			groupByColumns = cols;
			runGroupingQuery();
		},
		// Picking from the dropdown appends the column to the comma list (GROUP BY can
		// hold several columns) rather than replacing what's there.
		(chosen, input) => {
			const cur = input.value.trim();
			const parts = cur ? statement.commas(cur).filter(Boolean) : [];
			if (!parts.some((p) => p.toLowerCase() === chosen.toLowerCase())) parts.push(chosen);
			input.value = parts.join(', ');
		}
	);
	gbRow.appendChild(gbCombo);
	panel.appendChild(gbRow);

	// HAVING condition rows.
	havingConditions.forEach((cond, i) => panel.appendChild(renderHavingRow(cond, i)));

	// "+" bar: add a blank HAVING condition row (acts like the Criteria Area's bar).
	const addBar = document.createElement('div');
	addBar.className = 'grouping-add-bar';
	addBar.textContent = '+';
	addBar.title = messages.filter;
	addBar.addEventListener('click', () => {
		havingConditions.push({ field: '', operator: '=', value: '' });
		renderGrouping();
	});
	control(addBar, 'having+', messages.filter);
	panel.appendChild(addBar);
	restoreControl(panel);
}

// One condition as a criteria row. A condition that does not fit field,
// operator and value, such as EXISTS or a comparison of two columns, keeps
// its full text in the field cell with the other cells empty.
function conditionToLeaf(text) {
    const raw = {type:'Expression',operator:'',left:{type:'Identifier',name:text},right:{type:'Literal',value:''},not:false};
    let s = text, not = false;
    if (/^NOT\s*\(/i.test(s)) {
        const inner = whereStripOuterParens(s.replace(/^NOT\s*/i,''));
        if (inner !== s.replace(/^NOT\s*/i,'')) { s = inner; not = true; }
    }
    const l = statement.tokens(s) || [];
    const marks = l.filter(t => !t.depth && (/^(=|<>|!=|<|>|<=|>=)$/.test(t.text) || ['LIKE','IN','BETWEEN','IS'].includes(t.word)));
    if (marks.length !== 1 || !marks[0].start) return raw;
    const at = l.indexOf(marks[0]);
    let left = s.slice(0,marks[0].start).trim(), value = s.slice(marks[0].end).trim(), operator = marks[0].word || marks[0].text;
    if (l[at-1].word === 'NOT') {
        if (not) return raw;
        not = true;
        left = s.slice(0,l[at-1].start).trim();
    }
    if (!left || !value) return raw;
    if (operator === 'IS' && /^(NOT\s+)?NULL$/i.test(value)) {
        operator = /^NOT/i.test(value) ? '<>' : '=';
        value = '(None)';
    } else if (/^'(?:[^']|'')*'$/.test(value)) {
        const plain = value.slice(1,-1).replaceAll("''","'");
        if (plain.trim() === plain && !/^$|^-?\d+(\.\d+)?$|^['"(]/.test(plain) && !isExpression(plain) && plain !== 'Exists' && operator !== 'BETWEEN' && operator !== 'IS') value = plain;
    } else if (!/^-?\d+(\.\d+)?$/.test(value) && whereStripOuterParens(value) === value && !['BETWEEN','IS'].includes(operator) && !isExpression(value)) return raw;
    return {type:'Expression',operator,left:{type:'Identifier',name:left},right:{type:'Literal',value},not};
}
function whereStripOuterParens(str) {
    let s = str.trim();
    for (;;) {
        const l = statement.tokens(s);
        if (!l?.length || l[0].text !== '(' || l.findIndex((t,i) => i && !t.depth) !== l.length-1) return s;
        s = s.slice(1,-1).trim();
    }
}

// Combine sibling AST nodes joined by `ops` honoring SQL precedence (AND binds tighter
// than OR): uniform operator -> one flat multi-child group; mixed -> AND-runs nested
// under an OR.
function combineByPrecedence(nodes, ops) {
    if (nodes.length === 1) return nodes[0];
    if (ops.every(o => o === ops[0])) {
        return { type: 'LogicalExpression', operator: ops[0], not: false, children: nodes.slice() };
    }
    const orGroups = [];
    let run = [nodes[0]];
    for (let i = 0; i < ops.length; i++) {
        if (ops[i] === 'AND') run.push(nodes[i + 1]);
        else { orGroups.push(run); run = [nodes[i + 1]]; }
    }
    orGroups.push(run);
    const orChildren = orGroups.map(g => g.length === 1
        ? g[0]
        : { type: 'LogicalExpression', operator: 'AND', not: false, children: g });
    if (orChildren.length === 1) return orChildren[0];
    return { type: 'LogicalExpression', operator: 'OR', not: false, children: orChildren };
}

// Parse a WHERE clause into the criteria grid's AST, honoring parentheses so
// nested groups become the grid's nested grouping columns.
function whereClauseToAST(whereClause) {
    if (!whereClause) return null;
    const build = str => {
        let s = whereStripOuterParens(str), groupNot = false;
        if (/^NOT\s*\(/i.test(s)) {
            const afterNot = s.replace(/^NOT\s*/i,''), stripped = whereStripOuterParens(afterNot);
            if (stripped !== afterNot && statement.booleans(stripped)?.parts.length > 1) {
                groupNot = true;
                s = stripped;
            }
        }
        const cut = statement.booleans(s);
        if (!cut || cut.parts.length < 2 || cut.parts.some(p => !p)) return conditionToLeaf(s);
        const ast = combineByPrecedence(cut.parts.map(build),cut.marks);
        if (groupNot) ast.not = true;
        return ast;
    };
    return build(whereClause);
}

function findTableForColumn(columnName, tablesInQuery) {
    const found = [...tablesInQuery].filter(t => part.columns(t).includes(statement.unquote(columnName)));
    return found.length === 1 ? found[0] : null;
}

// Helper: Qualify a column name with table name if needed
function qualifyColumnName(columnName, tablesInQuery) {
    // If already qualified, return as-is
    if (columnName.includes('.')) {
        return columnName;
    }

    // If no joins, no need to qualify
    if (!tablesInQuery || tablesInQuery.size <= 1) {
        return columnName;
    }

    // Find which table this column belongs to
    const tableName = findTableForColumn(columnName, tablesInQuery);
    if (tableName) {
        return `${statement.quote(tableName)}.${columnName}`;
    }

    // If we can't find the table, return as-is (might cause ambiguity error, but better than breaking)
    return columnName;
}

// Helper: Convert AST to SQL WHERE clause string
function astToWhereClause(ast, tablesInQuery = null) {
    if (!ast) return '';
    if (ast.type === 'Expression') {
        // An "<Table> EXISTS" row only changes the join type (LEFT OUTER → INNER, handled
        // in walktree); it contributes nothing to the WHERE clause.
        if (ast.exists) return '';
        let left = ast.left?.name || '';
        // Skip not-yet-filled rows (e.g. a freshly added "+" bar row) so they
        // don't emit a broken "WHERE  = ''".
        if (!left.trim()) return '';
        // Qualify column name with table if joins are present
        left = qualifyColumnName(left, tablesInQuery);
        // A row without an operator holds a whole condition in its field cell.
        if (!ast.operator) return ast.not ? `NOT (${left})` : left;
        let op = ast.operator;
        let right = ast.right?.value;
        // A row still without a value filters nothing yet.
        if (!String(right ?? '').trim() || (op === 'BETWEEN' && !bounds(right))) return '';
        // "(None)" is the NULL sentinel (offered in the value dropdown when the operator is
        // "="). "<field> = (None)" emits "<field> IS NULL"; "<field> <>/!= (None)" emits
        // "<field> IS NOT NULL". (conditionToLeaf maps the reverse direction.)
        if (typeof right === 'string' && right.trim() === '(None)') {
            let nullExpr = null;
            if (op === '=') nullExpr = `${left} IS NULL`;
            else if (op === '<>' || op === '!=') nullExpr = `${left} IS NOT NULL`;
            if (nullExpr) return ast.not ? `NOT (${nullExpr})` : nullExpr;
        }
        // Add quotes for string literals if not numeric. Parenthesized values
        // (subqueries like `(SELECT ...)` or `IN (...)` lists) are left raw.
        if (
            typeof right === 'string' &&
            !/^-?\d+(\.\d+)?$/.test(right) && op !== 'BETWEEN' && op !== 'IS' &&
            !(right.startsWith("'") && right.endsWith("'")) &&
            !(right.startsWith('"') && right.endsWith('"')) &&
            !(right.startsWith('(') && right.endsWith(')')) && !isExpression(right)
        ) {
            right = `'${right.replace(/'/g, "''")}'`;
        }
        let expr = `${left} ${op} ${right}`;
        if (ast.not) expr = `NOT (${expr})`;
        return expr;
    } else if (ast.type === 'LogicalExpression' && Array.isArray(ast.children)) {
        let op = ast.operator || 'AND';
        // Convert placeholder & to SQL AND
        if (op === '&') op = 'AND';
        let children = ast.children.map(child => astToWhereClause(child, tablesInQuery)).filter(Boolean);
        // All children contributed nothing (e.g. every row was an "<Table> EXISTS" row) →
        // emit no WHERE fragment rather than an empty "()".
        if (children.length === 0) return '';
        if (children.length === 1) return ast.not ? `NOT (${children[0]})` : children[0];
        let joined = children.join(` ${op} `);
        if (ast.not) return `NOT (${joined})`;
        return `(${joined})`;
    }
    return '';
}

function renderOrderBySVG(selectStmt) {
    // An empty or incomplete query has no clauses; treat that as "no
    // clauses" so the placeholder renders instead of throwing on .groupBy etc.
    selectStmt = selectStmt || {};
    const svg = document.getElementById('orderby');
    const padding = 10;
    const rowHeight = 25;
    const width = svg.getBoundingClientRect().width;
    const height = svg.getBoundingClientRect().height;

    // Clear existing content
    svg.replaceChildren();

    // Background
    svg.appendChild(getSVGObject({
        type: 'rect',
        x: 0,
        y: 0,
        width: width,
        height: height,
        fill: '#f8f9fa',
        stroke: '#dee2e6'
    }));

    let yOffset = padding;
    let rowIndex = 0;

    // Helper function to add a row
    function addRow(label, content) {
        if (!content || (Array.isArray(content) && content.length === 0)) return;

        // Row background
        svg.appendChild(getSVGObject({
            type: 'rect',
            x: padding,
            y: yOffset,
            width: width - (padding * 2),
            height: rowHeight,
            fill: rowIndex % 2 === 0 ? '#ffffff' : '#f8f9fa',
            stroke: '#dee2e6'
        }));

        // Label
        const labelText = getSVGObject({
            type: 'text',
            x: padding + 5,
            y: yOffset + rowHeight/2 + 5,
            dominantBaseline: 'middle',
            fontSize: '12px',
            fontWeight: 'bold'
        });
        labelText.textContent = label;
        svg.appendChild(labelText);

        // Content
        let contentText = '';
        if (Array.isArray(content)) {
            if (content[0] && typeof content[0] === 'object' && content[0].column) {
                // Order by items with direction
                contentText = content.map(item => `${item.column} ${item.direction}`).join(', ');
            } else {
                // Group by columns
                contentText = content.join(', ');
            }
        } else {
            contentText = String(content);
        }

        const contentElement = getSVGObject({
            type: 'text',
            x: padding + 80,
            y: yOffset + rowHeight/2 + 5,
            dominantBaseline: 'middle',
            fontSize: '11px'
        });
        contentElement.textContent = contentText;
        svg.appendChild(contentElement);

        yOffset += rowHeight;
        rowIndex++;
    }

    // Interactive grid-click sort: a two-column table (column name | ASC/DESC).
    // Clicking the direction cell flips ASC<->DESC. This mirrors the persistent
    // gridSort state that drives the data-grid header triangles and the ORDER BY.
    function addSortRow(entry) {
        // Row background
        svg.appendChild(getSVGObject({
            type: 'rect', x: padding, y: yOffset, width: width - (padding * 2),
            height: rowHeight, fill: rowIndex % 2 === 0 ? '#ffffff' : '#f8f9fa', stroke: '#dee2e6'
        }));

        // Column 1: the column name
        const nameText = getSVGObject({
            type: 'text', x: padding + 5, y: yOffset + rowHeight / 2 + 5,
            dominantBaseline: 'middle', fontSize: '12px'
        });
        nameText.textContent = entry.col;
        svg.appendChild(nameText);

        // Column 2: ASC/DESC, clickable to flip direction
        const dirX = padding + Math.max(90, (width - padding * 2) * 0.55);
        const dirHit = getSVGObject({
            type: 'rect', x: dirX - 5, y: yOffset + 3, width: 56, height: rowHeight - 6, fill: 'transparent', rx: 3
        });
        dirHit.setAttribute('class', 'orderby-dir');
        dirHit.style.cursor = 'pointer';
        dirHit.setAttribute('pointer-events', 'all');
        dirHit.addEventListener('click', (e) => {
            e.stopPropagation();
            setColumnSortDir(entry.col, entry.dir === 'ASC' ? 'DESC' : 'ASC', entry.expr);
        });
        control(dirHit, 'dir' + rowIndex, entry.col + ' ' + entry.dir);
        svg.appendChild(dirHit);

        const dirText = getSVGObject({
            type: 'text', x: dirX, y: yOffset + rowHeight / 2 + 5,
            dominantBaseline: 'middle', fontSize: '11px', fontWeight: 'bold'
        });
        dirText.textContent = entry.dir;
        dirText.setAttribute('pointer-events', 'none');
        svg.appendChild(dirText);

        // Per-row delete "×" on the far right — faint until hovered, removes the
        // sort (mirrors the criteria grid's .criteria-row-delete).
        const del = getSVGObject({
            type: 'text', x: width - padding - 8, y: yOffset + rowHeight / 2 + 1,
            'text-anchor': 'middle', 'dominant-baseline': 'middle'
        });
        del.setAttribute('class', 'criteria-row-delete');
        del.textContent = '×';
        del.style.cursor = 'pointer';
        del.addEventListener('click', (e) => {
            e.stopPropagation();
            removeColumnSort(entry.col, entry.expr);
        });
        control(del, 'unsort' + rowIndex, messages.remove + ': ' + entry.col);
        svg.appendChild(del);

        yOffset += rowHeight;
        rowIndex++;
    }

    // One interactive row per sort term.
    const sortEntries = [];
    const seenSort = new Set();
    function pushSort(col, dir, expr) {
        if (col == null || col === '') return;
        const k = orderByKey(col);
        if (seenSort.has(k)) return;
        seenSort.add(k);
        sortEntries.push({ col: String(col), dir: String(dir || 'ASC').toUpperCase() === 'DESC' ? 'DESC' : 'ASC', expr: expr || String(col) });
    }
    for (const g of gridSort) pushSort(g.col, g.dir, g.expr);
    sortEntries.forEach(addSortRow);

    // Add rows for each clause
    addRow('GROUP BY:', selectStmt.group);

    addRow('HAVING:', selectStmt.having);

    // ORDER BY is rendered as the interactive table above (sortEntries).


    addRow('LIMIT:', selectStmt.limit);

    // The "+" bar's combobox. A result column is sorted by name. Anything else
    // typed there, such as a function, is written as it stands.
    function openOrderByCombo(bar) {
        const cols = griddata.length ? Object.keys(griddata[0]) : [];
        openCombo(bar, '', cols.map(value => ({ value })), { label: messages.sort, placeholder: messages.expression, commit: val => {
            if (val) addColumnSort(val, cols.some(c => orderByKey(c) === orderByKey(val)) ? quoteIdent(val) : val);
        } });
    }

    // "+" bar to add a new ORDER BY term (mirrors the criteria grid's add bar).
    // Only shown once a result set's columns are known; clicking opens an editable
    // combobox (free-form <input> + caret) — type an expression/column name or pick
    // a result column from the caret dropdown (ORDER BY can be a function/expression,
    // not just a column, so the field is free-form like the criteria grid's c2).
    if (griddata && griddata.length) {
        const darkMode = document.documentElement.getAttribute('data-theme') === 'dark';
        const barFill = darkMode ? '#2a2a2b' : '#eef0f2';
        const barHover = darkMode ? '#333333' : '#e2e6ea';
        const plusColor = darkMode ? '#0099FF' : '#0062E6';
        const barH = 22;
        const barW = width - padding * 2;
        const barY = yOffset;

        const bar = getSVGObject({
            type: 'rect', x: padding, y: barY, width: barW, height: barH,
            fill: barFill, stroke: barFill
        });
        bar.style.cursor = 'pointer';
        bar.setAttribute('pointer-events', 'all');
        bar.addEventListener('mouseenter', () => bar.setAttribute('fill', barHover));
        bar.addEventListener('mouseleave', () => bar.setAttribute('fill', barFill));
        bar.addEventListener('click', () => openOrderByCombo(bar));
        control(bar, 'sort+', messages.sort);
        svg.appendChild(bar);

        const plus = getSVGObject({
            type: 'text', x: width / 2, y: barY + barH / 2 + 1,
            'text-anchor': 'middle', 'dominant-baseline': 'middle',
            'font-size': '16px', 'font-weight': '700'
        });
        // Inline style (not a fill attribute) so the blue beats the dark-mode
        // "#orderby text { fill:#d4d4d4 }" rule in styles.css.
        plus.style.fill = plusColor;
        plus.textContent = '+';
        plus.setAttribute('pointer-events', 'none');
        svg.appendChild(plus);

        yOffset += barH;
    }

    // If no clauses, show placeholder
    if (yOffset === padding) {
        const placeholderText = getSVGObject({
            type: 'text',
            x: width/2,
            y: height/2,
            textAnchor: 'middle',
            dominantBaseline: 'middle',
            fontSize: '12px',
            fill: '#999'
        });
        placeholderText.textContent = '';
        svg.appendChild(placeholderText);
    }
    restoreControl(svg);
}
  // FiveQL's SVG cells answer only the mouse. Each control also takes focus,
  // and Enter or Space clicks it. Focus returns to the same control after the
  // redraw an edit causes.
  function control(node, key, label) {
    node.setAttribute("role","button");
    node.setAttribute("tabindex","0");
    node.setAttribute("aria-label",label);
    node.dataset.control = key;
    node.addEventListener("keydown",e => {
      if (e.key !== "Enter" && e.key !== " ") return;
      e.preventDefault();
      lastControl = key;
      node.dispatchEvent(new MouseEvent("click",{bubbles:true}));
    });
  }
  function restoreControl(area) {
    if (!lastControl || document.activeElement !== document.body) return;
    area.querySelector('[data-control="'+lastControl+'"]')?.focus();
  }
  document.addEventListener("focusin",e => {
    if (!e.target.closest(".criteria-combo,.criteria-editor") && e.target.dataset.control !== lastControl) lastControl = "";
  },{signal});
  const drawCriteria = criteriagrid.create;
  criteriagrid.create = function(ast) {
    drawCriteria.call(this,ast);
    const area = document.getElementById("grid-content"), named = new Set();
    const cells = [...area.querySelectorAll("rect[data-id]")];
    const at = id => id.slice(1).split("r").map(Number);
    const last = Math.max(...cells.map(c => at(c.dataset.id)[1]));
    for (const cell of cells) {
      const [col,row] = at(cell.dataset.id), text = cell.nextElementSibling?.textContent.trim() || "";
      if (row === last) {
        if (col === 0) control(cell,"criteria+",messages.filter);
      } else if (col < 4) {
        const name = [messages.criteria,messages.operator,messages.field,"NOT"][col];
        control(cell,cell.dataset.id,(row+1)+" "+name+(text && text !== name ? ": "+text : ""));
      } else {
        const group = Object.keys(this.metadata).find(k => this.metadata[k].consolidated && k.split(",").includes(cell.dataset.id));
        if (!group || named.has(group)) continue;
        named.add(group);
        control(cell,cell.dataset.id,"AND / OR: "+(this.metadata[group].label || "AND"));
      }
    }
    fitLabels(area);
    restoreControl(area);
  };
  // A label wider than its cell is drawn shortened, with the full text as its
  // tooltip. The full text stays in the cell, where the grid reads it. A whole
  // condition takes the width of its row.
  function fitLabels(area) {
    const text = (row,col) => area.querySelector('rect[data-id="c'+col+'r'+row+'"]')?.nextElementSibling;
    for (const cell of [...area.querySelectorAll("rect[data-id]")]) {
      const [col,row] = cell.dataset.id.slice(1).split("r").map(Number), label = cell.nextElementSibling;
      if (col > 2 || !label?.textContent.trim()) continue;
      const alone = col === 2 && !text(row,1)?.textContent.trim() && !text(row,0)?.textContent.trim();
      const x = +cell.getAttribute("x"), end = alone ? area.querySelector('rect[data-id="c0r'+row+'"]') : cell;
      const room = +end.getAttribute("x") + +end.getAttribute("width") - x - (col === 0 || alone ? 24 : 8);
      if (label.getComputedTextLength() <= room) continue;
      const short = label.cloneNode(true), full = label.textContent.replace(/\s+/g," ").trim();
      short.setAttribute("text-anchor","start");
      short.setAttribute("x",x+5);
      short.classList.add("short-label");
      label.style.visibility = "hidden";
      area.append(short);
      let low = 0, high = full.length;
      while (low < high) {
        const middle = Math.ceil((low+high)/2);
        short.textContent = full.slice(0,middle)+"…";
        if (short.getComputedTextLength() <= room) low = middle; else high = middle-1;
      }
      short.textContent = full.slice(0,low)+"…";
      const tip = svg("title",{});
      tip.textContent = full;
      cell.append(tip);
    }
  }
  // Bind the editor to the SELECT being edited. Only the clauses that changed
  // here are rewritten.
  let last = {}, lastExists = [], lastPart;
  function clauses() {
    return {where:astToWhereClause(criteriagrid.ast,new Set(criteriagrid.getQueryTables().tableNames)),
      group:groupByClause(),having:havingClause()};
  }
  // An "Exists" row makes its table's join INNER. Removing the row, or
  // marking it NOT, restores the outer join.
  function applyExists(joins) {
    const {existsTables,notExistsTables = []} = criteriagrid;
    for (const j of joins) {
      if (!["LEFT OUTER JOIN","INNER JOIN"].includes(j.type)) continue;
      if (existsTables.includes(j.alias) && !notExistsTables.includes(j.alias)) j.type = "INNER JOIN";
      else if (lastExists.includes(j.alias) || notExistsTables.includes(j.alias)) j.type = "LEFT OUTER JOIN";
    }
    lastExists = existsTables.slice();
  }
  function runQuery() {
    const core = part.core();
    if (signal.aborted || !core) return;
    const now = clauses();
    applyExists(core.joins);
    for (const key of Object.keys(now)) if (now[key] !== last[key]) core[key] = now[key];
    last = now;
    part.write(core,gridSort.map(s => [s.expr,s.dir,s.nulls].filter(Boolean).join(" ")).join(", "));
    if (!groupingSuppressRender) renderGrouping();
    refreshOrderByArea();
    update();
  }
  function sync() {
    const core = part.core();
    gridSort = parseOrderBy(part.order()).map(it => ({...it,col:orderByDisplay(it.expr)}));
    groupByColumns = core?.group ? statement.commas(core.group) : [];
    const having = core?.having ? statement.booleans(core.having) : null;
    const leaves = !having ? [] : having.marks.includes("OR") ? [conditionToLeaf("("+core.having+")")] : having.parts.map(conditionToLeaf);
    havingConditions = leaves.map(c => c.not ? {field:astToWhereClause(c),operator:"",value:""} : {field:c.left.name,operator:c.operator,value:c.right.value});
    const joined = core?.joins || [];
    // Unchanged criteria keep their unfinished rows and open connectors.
    const same = lastPart === part.key() && (core?.where || "") === last.where;
    lastPart = part.key();
    const absent = joined.filter(j => j.type === "LEFT OUTER JOIN" && (criteriagrid.notExistsTables || []).includes(j.alias)).map(j => j.alias);
    criteriagrid.notExistsTables = absent;
    // A right outer join already keeps only rows of its table. With every
    // table shown, that is listed too, though the row changes nothing.
    criteriagrid.existsTables = [...joined.filter(j => j.type === "INNER JOIN" || (j.type === "RIGHT OUTER JOIN" && part.shownAll())).map(j => j.alias),...absent];
    lastExists = criteriagrid.existsTables.slice();
    criteriagrid.create((same && criteriagrid.ast) || whereClauseToAST(core?.where) || {});
    last = clauses();
    renderGrouping();
    renderOrderBySVG(core);
  }
  criteriagrid.setupEventListeners();
  return {sync, redraw() { criteriagrid.create(criteriagrid.ast || {}); refreshOrderByArea(); },
    results(rows) { griddata = rows; refreshOrderByArea(); },
    direction: columnSortDir,
    sort(col) {
      const dir = columnSortDir(col);
      if (dir === "DESC") removeColumnSort(col);
      else setColumnSortDir(col,dir ? "DESC" : "ASC");
    }
  };
}
