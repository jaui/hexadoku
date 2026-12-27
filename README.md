hexadoku
========

Hexadoku (16x16 Sudoku) solver in Go — solves classic 9x9 Sudoku, the
five-grid samurai layouts of both sizes (Elektor's *Hexamurai*), the six
grids on the faces of Elektor's *Hexadocube*, the chequerboard rule of its
*EUC Penta-Hexadoku*, and the three summer puzzles whose alphabet is
wider than a hexadoku's — the 36x36 *Alphanumski* and the two 25x25 grids,
*AlphaSudoku* and *Alfadoku*.
Hexadokus were published as reader puzzles in the Elektor magazine:
each row, column and 4x4 box must contain the hex digits 0-F exactly once.

The original C++ brute-force/constraint solver is kept for reference in
`cpp/hexadoku.cpp`.

A write-up of every problem hit while building this and how it was
solved is in [`docs/werkstattbericht.html`](docs/werkstattbericht.html)
(German): solver data layout, the PDF toolchain dead end, grid detection
in scans, how the puzzle/solution pairing was derived from the data, and
the two Hexamurai arrangements.

Five more pages in `docs/` (German) visualise the special puzzles Elektor
printed instead of, or alongside, a plain hexadoku — the geometry of each
one drawn from the very files in `puzzles/` that the solver reads:
[`hexamurai.html`](docs/hexamurai.html) (the two five-grid arrangements),
[`hexadocube.html`](docs/hexadocube.html) (six faces, with a fold slider
from the printed net to the cube), [`penta-hexadoku.html`](docs/penta-hexadoku.html)
(the chequerboard rule), [`digest.html`](docs/digest.html) (the sixteen
prize codes and where they land) and
[`fremdformate.html`](docs/fremdformate.html) (the Alfadoku, Alphanumski
and AlphaSudoku, and the second solver core their alphabets needed).
[`docs/index.html`](docs/index.html) links them all.

[`docs/suchbaum.html`](docs/suchbaum.html) (German) steps through the
search interactively: candidates per cell, which cell falls as a naked
and which as a hidden single, the MRV cell picked as the branch point
with the candidate histogram that explains the choice, contradictions,
and the decision path with its discarded branches. Same algorithm as
`solver.go`, reimplemented in JavaScript; the branch counts match the Go
version on all four built-in puzzles. Open it from a local web server
(`file://` works in most browsers but Chrome is restrictive).

Algorithm
---------

Instead of blind brute force the search tree is pruned:

1. **Constraint propagation** to a fixpoint:
   - *naked singles*: a cell with exactly one candidate is assigned
   - *hidden singles*: a value with exactly one possible cell in a
     row/column/box is assigned
2. **Backtracking with MRV heuristic** (minimum remaining values):
   branch on the cell with the fewest candidates, so the tree stays as
   narrow as possible. This is the Norvig-style approach the C++ version
   already used, plus hidden singles.

amd64 optimizations
-------------------

- Candidate sets are `uint16` bitmasks (bit *v* = value *v* possible),
  so eliminate/count/pick are single register instructions.
- `math/bits.OnesCount16` / `TrailingZeros16` compile to `POPCNT` / `TZCNT`.
- The complete solver state is one flat ~350-byte struct
  (`[16]uint16` row/col/box masks + `[256]uint8` grid). Backtracking
  saves/restores it with a plain struct copy (vectorized moves) —
  no heap allocation in the hot path. The C++ version allocated a full
  board object with 256 `vector<bool>` cells per search node.

Typical numbers, best of five runs on a quiet i7-1365U: built-in Elektor
puzzle 27.5 µs per solve; hardest downloaded hexadoku (`extra3.txt`)
2.8 ms; Norvig's `top95` hard-sudoku collection ~85 µs per puzzle. The hot
routines are specialized separately for 9x9 and 16x16 (`solver.go`), which
gains another ~13% on hard hexadokus compared to one size-generic core.
A second machine (Ryzen 5 5600X, `GOAMD64=v3`) lands within about 10% of
these; both columns are in
[`docs/README_project_transfer.md`](docs/README_project_transfer.md).

The old C++ solver no longer fits beside those figures. It has no internal
timer, so the only thing to measure is its process runtime, and that is
now under 8 ms — less than an empty `cmd /c exit` costs on the same box.
Earlier revisions of this README quoted ~600 ms for it; that does not
reproduce on either machine, and process runtime has stopped being a
usable unit at this speed.

Samurai layouts (Hexamurai)
---------------------------

Elektor's double issues 7-8/2009 and 7-8/2011 printed a **Hexamurai**
(designer Claude Ghyselen): five 16x16 grids overlapping in a cross. The
magazine states the grids cannot be solved separately, and that is
literally true — the middle grid on its own is ambiguous, and only what
reaches it through the shared cells pins it down.

The two issues do not use the same arrangement, and neither is the
textbook cross. Both were read off the printed clue positions and are
confirmed by the puzzles solving uniquely — the 2009 pinwheel in 0.8 ms
over 65 branch nodes, the 2011 plus in 11 s over 3 364 151. Five orders
of magnitude lie between them, and the reason is visible in the unit
count alone: every row, column and box of the 2011 middle grid coincides
with a unit of an outer grid, so the middle grid adds no constraint and
leaves four only pairwise coupled grids at 30% clue density.
[`docs/hexamurai.html`](docs/hexamurai.html) (German) draws both
arrangements side by side and carries the census that derivation rests
on. A classic cross is available too (`-gen samurai`), in both sizes.

All of them are handled by the same code, with the grid corners as the
only difference. The table is the map of the whole solver, three cores
and the geometry they are driven by; `run()` in `hexadoku.go` picks one
per puzzle, the wide core first, then the general one, then the
specialized pair:

| file | role |
| --- | --- |
| `chars.go` | value ↔ character encoding, shared by every variant |
| `variant.go` | geometry: cells, units, and the text raster they sit on |
| `general.go` | solver core driven by a `variant` (any unit list), `uint16` masks |
| `alpha.go` | the same search over `uint64` masks, for alphabets past 16 values |
| `solver.go` | the hand-written 9x9 / 16x16 cores, the reference the other two are tested against |
| `murai.go` | the five-grid arrangements, the chequerboard, CLI glue |
| `cube.go` | the six faces of the hexadocube, folded up in 3D |
| `digest.go` | the block/code assignment layer of the 2011 digest |
| `grey.go` | the grey answer cells and the prize code announced for them |
| `split.go` | taking a file apart into its puzzles |

The abstraction is the *unit*: a group of `n` cells that must contain
every value exactly once. Rows, columns and boxes of a plain grid are
units; in a samurai the units of all five grids are declared over one
shared cell pool, so a cell in an overlap simply belongs to two rows, two
columns and one (shared) box. Units with identical cell sets are merged,
which is what makes the redundancy of the 2011 middle grid visible.
Propagation crosses the seams by itself — there is no special case for
the overlaps anywhere in the solver.

The general core used to cost about 17% over the specialized 16x16 core
on a plain hexadoku. It no longer does: propagation looks only at units
an assignment can have changed - every cell carries the set of units
whose picture it touches, precomputed as a bitmask, and `assign` ORs it
into the board's dirty set - so a node no longer sweeps every cell and
every unit several times over. On the built-in puzzle the general core
now runs at 26 µs against the specialized core's 28 µs. Naked and hidden
singles are monotone, so the fixpoint is the same one the full sweep
reached; `propagate_test.go` keeps that sweep as an oracle and checks
every puzzle in the archive for identical branch-node counts. The
specialized cores in `solver.go` stay as they are: they are the
reference, and `go test` cross-checks the general core against them on
all 102 reconstructed Elektor hexadokus. The profile that led here, and
what `-unique` gained by searching the tree once instead of twice, are in
[`docs/werkstattbericht.html`](docs/werkstattbericht.html).

Samurai puzzles are recognized by their cell count and are written on a
character raster — one line per row, blanks where no grid covers the
position, so the blanks carry meaning:

    hexadoku.exe puzzles\elektor\2009-07_08.txt
    hexadoku.exe -gen hexamurai -count 1     # minimal, takes a while
    hexadoku.exe -gen samurai                # 9x9 version, ~0.3 s

**`cmd/muraiextract`** reads a Hexamurai out of a PDF. Unlike the normal
Hexadoku pages, where the puzzle is a graphic, these two pages carry
every clue as a text glyph, so the transcription is exact rather than
OCR: the glyph positions form one regular lattice across all five grids,
and fitting that lattice maps each glyph to its cell. What makes that fit
survive the article text on the same page — which contains "0 to F" and
"4x4", looking exactly like clues — is in
[`docs/werkstattbericht.html`](docs/werkstattbericht.html). The
arrangement itself is not assumed: every known one is tried at every
offset that fits, and one must place all clues on real cells without
breaking a rule.

    go build -o muraiextract.exe ./cmd/muraiextract
    muraiextract.exe -pdftotext <poppler>\pdftotext.exe -page 124 ^
                     -solver .\hexadoku.exe -force ^
                     -o puzzles\elektor\2009-07_08.txt ^
                     elektor_pdfs\Elektornonlinear.ir2009-07_08.pdf

`muraiextract`, `alphaextract` and `cubeextract` only replace a file that
exists when `-force` is given; without it they refuse and leave it alone.

Reading the glyphs and fitting the lattice are shared with
`cmd/alphaextract`, which does the same for the three wide puzzles below;
both live in `internal/pdftext`.

Hexadocube
----------

The double issue 7-8/2010 printed a **Hexadocube** (same designer): six
hexadokus on the faces of a cube, drawn unfolded across pages 60-61 — the
article calls it the development.

The faces are linked by the cells lying on the cube edge between them.
Such a cell is one cell seen from two sides and is drawn once on each
face, so both drawings must carry the same value. At each of the eight
cube corners three faces meet and three drawn cells coincide. The whole
border ring is left empty in the printed puzzle, which is why a single
face is not a hexadoku with 84 clues but a fragment.

Rather than tabulate those twelve identifications and the orientation of
each, `cube.go` folds the net up: every face gets an origin and two axes
as integer 3D vectors, propagated from its neighbour in the development
by a quarter turn about the shared edge, and cell `(r, c)` of a face
lands on the lattice point `O + r*V + c*U` on the surface of a cube of
side 15. Cells that end up at the same point *are* the same cell — the
identification falls out of the coordinates, in the right orientation,
with nothing to get wrong per edge. What comes out is 1352 cells in 276
units: the 288 units of six grids collapse to 276 because a boundary line
of one face *is* a line of its neighbour, one unit declared twice, which
`addUnit` merges — the same dedup that merges the shared boxes of a
samurai.

That census is the check on the fold, and
[`docs/hexadocube.html`](docs/hexadocube.html) (German) has it in full,
with a slider that folds the printed net up into the cube. A generated
hexadocube (`-gen hexadocube`, in `puzzles/hexadocube_generated.txt`) has
431 clues and solves in 59 ms over 10 844 branch nodes.

EUC Penta-Hexadoku
------------------

The double issue 7-8/2012 printed an **EUC Penta-Hexadoku**, again by
Ghyselen, and its geometry turns out to be nothing new: measured off the
page, its five grid corners are character for character the pinwheel of
the 2009 Hexamurai. What is new is one rule on top of the hexadoku ones,
and it is not a unit at all:

> the even numbers (0,2,4,6,8,A,C,E) only appear on a coloured
> background, while the uneven numbers (1,3,5,7,9,B,D,F) only appear in
> white squares

— a chequerboard, hence EUC for even/uneven chequerboard. Put the other
way round, no two neighbouring cells may hold values of the same parity.

That is a *per-cell* restriction, so it does not fit the unit
abstraction. It became one array, `variant.allow`, which `cand` masks
with instead of the constant `all`; for every other layout the array
holds `all`, so the rule costs one load in place of one immediate and
nothing else. Every unit has eight coloured and eight white cells, so the
rule is satisfiable, and it halves the candidates of every cell before
any propagation runs. How the phase of the colouring was read off the
page, and why it stays consistent across the overlaps, is in
[`docs/penta-hexadoku.html`](docs/penta-hexadoku.html) (German).

Since the geometry is shared with the hexamurai, the cell count cannot
tell the two apart, and a file asks for the layout by name:

    # variant: penta-hexadoku

`puzzles/penta_generated.txt` shows what the rule is worth: its 193 clues
solve uniquely in 9.6 ms as a penta-hexadoku, and the same 193 clues read
as a plain hexamurai are ambiguous.

Hexadoku 'Digest'
-----------------

Issue 3/2011 printed a **Hexadoku 'Digest'**: an ordinary 16x16 grid with
73 clues and sixteen marked horizontal blocks of five cells, and one rule
that is not a rule of sudoku at all — the blocks take the prize codes of
sixteen earlier Hexadokus, one code each. The article names the set — the
sixteen monthly issues from January 2009 to June 2010 — and no more.
Which block belongs to which month is *not* given: the bijection is part
of the puzzle, and the extra knowledge is an unordered set of sixteen
strings. All sixteen are recoverable from the archive, each of them twice
over, which is what makes the reading trustworthy;
[`docs/digest.html`](docs/digest.html) (German) lists them and where each
one lands.

A five-cell block matching a whole given string does not fit the unit
abstraction, so `digest.go` puts one more layer of search around the
ordinary one: pick the block with the fewest codes still fitting, try
each, and let propagation between two assignments do the rest — the same
MRV idea as the cell search, one level up. It is a strong filter, and the
puzzle falls in **16 branch nodes**. The same 73 clues *without* the
block rule have more than one solution, exactly as the article claims,
and the grey answer cells give `9302F` — what the printed grid shows in
the same place.

`puzzles/elektor/2011-03.txt` carries the whole thing in its header:

    # variant: digest
    # codes: 4395C 3097D 813D2 ... C81BA 6B310
    # block: r1c2-c6
    # block: r2c8-c12
    ...

Alfadoku, Alphanumski and AlphaSudoku
------------------------------------

Three summer double issues printed puzzles whose geometry is the plainest
of the whole series — rows, columns and boxes of a single grid — and
which were still out of reach for a long time. What stood in the way was
the alphabet, not the layout:

| issue | puzzle | grid | alphabet | extra rule |
| --- | --- | --- | --- | --- |
| 7-8/2006 | *Alfadoku* (S. Jobse, a reader) | 25x25 in 5x5 boxes | `A`-`Y` | none |
| 7-8/2007 | *Alphanumski* (Gery Szcepanski) | 36x36 in 6x6 boxes | `0-9A-Z` | none |
| 7-8/2008 | *AlphaSudoku* (Ghyselen) | 25x25 in 5x5 boxes | `1-9A-P` | nine embedded 9x9 sudokus |

The AlphaSudoku's extra rule is nine shaded 3x3 blocks, one in the middle
of each of the nine middle 5x5 boxes. That makes two additions: a shaded
cell takes a digit and no letter, which is the same per-cell `allow` mask
the penta-hexadoku uses for its chequerboard; and each block holds 1-9
once, which is nine more units — of *nine cells over nine values*, where
every other unit of this puzzle has twenty-five of each. The rows and
columns of the embedded sudoku need no units of their own: a shaded row
crosses three blocks, so nine of its cells take digits only, and the
25-cell row already holds each digit exactly once.

A candidate set is a bitmask, one bit per value, and the whole hot path
depends on that, so 36 values are a different data type rather than a new
layout. `alpha.go` therefore carries the same search over `uint64` masks
with one real generalization — a unit knows its own size and its own
value set, which is what the nine blocks need. The 9/16 cores in
`solver.go` and the `uint16` core in `general.go` are untouched. The cell
count cannot recognize any of the three (`countTokens` knows only
`0-9A-F`), so a file names its layout, and the same binary solves it:

    # variant: alphasudoku
    # grey: r20c6-c11
    # code: HKCEAO

None of the three issues ever printed a solution grid, only the code for
the answer cells two issues later — `IDRFBV` in 10/2006, `LVC4ZM1` in
10/2007 and `HKCEAO` in 10/2008. Six or seven named cells out of 625 or
1296 cannot agree by accident, so reproducing the code confirms the
transcription, the rule model and the solver at once; the solver checks
the claim itself, because it is the part that knows the alphabet.

They behave nothing alike. The AlphaSudoku falls to propagation **without
a single branch**. The Alfadoku is the hardest puzzle in this archive by a
wide margin — **454055 branch nodes**, about five seconds — which is what
readers ran into in 2006, and it is uniquely solvable after all. The
Alphanumski as printed has **two solutions**, differing in four cells that
form a rectangle around which `9` and `X` can be swapped; none of the four
is a grey cell, so both give the same code and `-unique` reports exactly
that. [`docs/fremdformate.html`](docs/fremdformate.html) (German) has the
magazine's own wording for each rule, the announced codes, and the reader
letters the Alfadoku produced.

    hexadoku.exe -unique puzzles\elektor\2006-07_08.txt
    hexadoku.exe -unique puzzles\elektor\2008-07_08.txt
    hexadoku.exe -unique puzzles\elektor\2007-07_08.txt

**`cmd/alphaextract`** reads all three out of the PDF text layer, exactly
as `muraiextract` does for the Hexamurai, on the shared lattice fit in
`internal/pdftext`. A puzzle printed across a double page needs one fit
per page, joined left to right, and the halves need not be equal:

    go build -o alphaextract.exe ./cmd/alphaextract
    alphaextract.exe -pdftotext <poppler>\pdftotext.exe -variant alphasudoku ^
                     -page 118 -force -o puzzles\elektor\2008-07_08.txt ^
                     elektor_pdfs\Elektornonlinear.ir2008-07_08.pdf
    alphaextract.exe -pdftotext <poppler>\pdftotext.exe -variant alphanumski ^
                     -page 140 -page2 141 -force ^
                     -o puzzles\elektor\2007-07_08.txt ^
                     elektor_pdfs\Elektornonlinear.ir2007-07_08.pdf
    alphaextract.exe -pdftotext <poppler>\pdftotext.exe -variant alfadoku ^
                     -page 131 -page2 132 -force ^
                     -o puzzles\elektor\2006-07_08.txt ^
                     elektor_pdfs\Elektuur2006-07_08.pdf

Note that `-gen` does not produce these. For the AlphaSudoku a random
full grid cannot even be built: the 81 shaded cells are locked to nine of
the twenty-five values and the nine blocks each need all nine digits, so
a greedy random fill keeps painting itself into a corner. The rule that
makes the puzzle easy to solve makes a grid hard to invent.

Build and test
--------------

Requires Go 1.26.7 or newer, as `go.mod` says (amd64 recommended). There
are no external modules — the project is standard library only, so with
such a version `go build` works offline. An older one, from Go 1.21 on,
tries to download the matching toolchain first.

    go build -o hexadoku.exe .
    go vet ./...
    go test ./...                      # a minute or two, mostly the three wide puzzles
    go test -run TestPentaSolve .      # a single test
    go test -bench . -run '^$' .       # the two core benchmarks

Optionally `set GOAMD64=v3` before building to allow BMI/AVX codegen,
worth a few per cent.

The helper tools below are separate binaries, built one at a time:

    go build -o hexextract.exe ./cmd/hexextract

and likewise `alphaextract`, `muraiextract`, `cubeextract` and
`elektordl`.

`.\validate_elektor.ps1` is the end-to-end acceptance run over the whole
reconstructed Elektor archive. It must finish with

    validation: 85 verified, 22 unverified, 0 fail, 2 special format

Branch-node counts are deterministic and are the real evidence that a
change broke nothing; the times beside them are machine-dependent, and
[`docs/README_project_transfer.md`](docs/README_project_transfer.md)
holds them for the two machines this was measured on.

Reference build of the old solver: `g++ -O2 --std=c++11 cpp/hexadoku.cpp -o cpp/hexadoku_cpp.exe`

Usage
-----

    hexadoku.exe                       solve the built-in Elektor puzzle
    hexadoku.exe puzzles\extra3.txt    solve puzzle file(s)
    hexadoku.exe -unique file          also check solution uniqueness
    hexadoku.exe -compact file         print only the solution grids
    hexadoku.exe -timeout 60 file      give up on a puzzle after 60 seconds
    hexadoku.exe -bench 1000 file      timing statistics
    hexadoku.exe -gen 16 -count 3      generate minimal hexadoku puzzles
    hexadoku.exe -gen 9 -tries 300     generate hard minimal sudokus
    hexadoku.exe -gen samurai          generate a 9x9 samurai
    hexadoku.exe -gen hexamurai        generate a 16x16 hexamurai
    hexadoku.exe -gen penta            generate an EUC penta-hexadoku
    hexadoku.exe -gen hexadocube       generate a hexadocube

`-timeout` is off by default. It covers solving a puzzle and the proof
asked for with `-unique`; whatever was found until then is still printed.
With `-compact` a blank line separates the solutions of several puzzles;
everything but the grids goes to standard error. `-bench` also works for a
collection with one puzzle per line. An option that has no effect, such as
`-bench` with `-compact` or `-timeout` with `-gen`, is named on standard
error.

| exit code | meaning |
| --- | --- |
| 0 | every puzzle solved |
| 1 | an unreadable file, a damaged puzzle, no solution, a prize code that does not match, or output that cannot be written |
| 2 | wrong options |
| 3 | `-timeout` struck, and nothing worse happened |

Puzzle file format (auto-detected):

- 16x16: hex digits `0-9a-fA-F`, empty cells `.` `*` `_`, other
  characters ignored, `#` starts a comment line
- 9x9: digits `1-9`, empty cells `0` `.` `*` `_` (81 cells total)
- collections: one complete puzzle per line (e.g. Norvig's `top95.txt`);
  the statistics cover the puzzles that were solved
- 16x16 letter format `a-p` (some puzzle collections) is auto-detected
- the multi-grid layouts, on a character raster with blanks between the
  grids, by their number of cells: `samurai` 369, `hexamurai-plus` 768,
  `hexamurai` (the pinwheel) 1088, `hexa-samurai` 1216 and `hexadocube`
  1536 — six 16x16 faces on a 64x48 raster, the shared cells drawn once
  per face
- several puzzles may share a file, separated by blank lines, the
  multi-grid layouts included; a header belongs to the puzzle below it
  only. A puzzle without one below a `penta-hexadoku` or `digest` has the
  cell count of a plain layout and is solved as such only if that gives a
  unique solution; otherwise it is an error, for its header may just be
  missing
- titles — lines with words in them or a date alone — are skipped, and so
  are lines with fewer than nine cells above and below a grid, like `1)`.
  Their cells never fill up a grid that misses some. What looks like a
  puzzle but has the wrong number of cells, be it that some are missing or
  that the empty ones are written as `x` or `?`, is reported with its
  number or line. Such a puzzle, or one that cannot be solved, makes the
  exit code 1, and the others are still solved
- a `# variant: <name>` header line overrides the cell count, which is
  what tells an `euc-penta-hexadoku` from the `hexamurai` it shares its
  geometry with (`hexamurai`, `hexamurai-plus`, `samurai`,
  `hexa-samurai`, `penta-hexadoku`, `hexadocube`, `digest`; `hexadoku`
  and `sudoku` name the plain grids). An unknown name is an error. Like
  the other headers it counts only at the start of a comment line, in
  upper or lower case, and `-gen` writes it before every multi-grid puzzle
- `digest` additionally reads `# codes:` and `# block: r<row>c<a>-c<b>`
  lines from the same header
- `alphanumski` (36 lines of 36 characters over `0-9A-Z`),
  `alphasudoku` (25 over `1-9A-P`) and `alfadoku` (25 over `A-Y`) *must*
  be named in the header — their alphabets are wider than the cell
  counter understands
- `# grey: r<row>c<a>-c<b>` names the answer cells (repeatable) and the
  optional `# code:` the claim the solver verifies against them, both in
  upper or lower case. They work for every layout, but not in a
  collection with one puzzle per line
- UTF-8, with or without a byte order mark, or UTF-16 with one, as `>` in
  Windows PowerShell 5.1 writes it; a byte that is not UTF-8 counts as `?`

The generator (`-gen`) produces *minimal* puzzles: clues are removed in
random order while the solution stays unique, so in the result removing
any single clue would lose uniqueness. For the multi-grid layouts that
holds only up to a budget of 20000 branch nodes per clue: a clue whose
removal cannot be judged within it stays in, so it may be redundant.
`-tries N` generates N candidates of a plain 9x9 or 16x16 puzzle and keeps
the hardest (measured in branch nodes); `-seed` makes runs reproducible.

Puzzles
-------

`puzzles/` contains test data:

- `easy/medium/extreme.txt` — from [fiskmoz/Hexadoku-Solver](https://github.com/fiskmoz/Hexadoku-Solver)
  (note: `medium.txt` has multiple solutions)
- `extra1-3.txt` — hard instances from [fedorkanin/hexadoku](https://github.com/fedorkanin/hexadoku)
- `supersudoku.txt` — from [MarcoVad/anydoku-sudoku-solver](https://github.com/MarcoVad/anydoku-sudoku-solver)
- `top95.txt`, `hardest.txt` — 9x9 benchmark collections from [norvig.com](https://norvig.com/sudoku.html)
- `inkala2012.txt` — Arto Inkala's "world's hardest sudoku" (2012)
- `generated_sudoku.txt`, `generated_hexadoku.txt`,
  `samurai_generated.txt`, `hexasamurai_generated.txt`,
  `penta_generated.txt`, `hexadocube_generated.txt` — hard puzzles
  produced by `-gen` (this solver)
- `elektor/2009-07_08.txt`, `elektor/2011-07_08.txt` — the two genuine
  Elektor Hexamurai, read exactly from the PDF text layer
- `elektor_2012_06.txt` — the genuine Elektor Hexadoku from the
  June 2012 issue (p. 76), transcribed from the archive.org scan
  ([ElektorMagazine collection](https://archive.org/details/ElektorMagazine));
  `elektor_2012_03_solution.txt` is the March 2012 solution grid printed
  on the same page (transcription cross-checked: the grey cells spell
  the published prize key 78BE0)

More hexadokus: Elektor publishes one in every issue
(https://www.elektormagazine.com, search "Hexadoku").

Elektor archive tools
---------------------

Old Elektor issues (2006-2016, the Hexadoku era) are preserved on
archive.org. Two helper tools fetch and mine them:

**`cmd/elektordl`** downloads issues as PDF into `elektor_pdfs/`
(git-ignored, kept for manual checking):

    go build -o elektordl.exe ./cmd/elektordl
    elektordl.exe            # fetch 2006+ from the known archive.org items
    elektordl.exe -dry       # only list
    elektordl.exe -from 1980 -to 1985   # other years, -all for everything

**`cmd/hexextract`** pulls the puzzles out of the PDFs. The magazines
print the current puzzle as a *graphic* but the previous issue's
solution as *text*, so extraction works in two phases:

    hexextract.exe -pdftoppm <poppler>\pdftoppm.exe ^
                   -tesseract "C:\Program Files\Tesseract-OCR\tesseract.exe" ^
                   "elektor_pdfs\*.pdf"     # phase A, per issue
    hexextract.exe -chain -solver .\hexadoku.exe   # phase B, build puzzles

Phase A finds the Hexadoku page, renders it (poppler pdftoppm) and
detects the 17x17 grid lines geometrically, storing which cells carry a
clue (the *mask*). The printed previous-issue solution comes from the
PDF text layer on born-digital issues; on scanned ones the same lattice
detection finds the dense grid and tesseract reads it.

Scans need four things a born-digital page does not: deskewing before any
line detection (`deskew.go`), a rigid 17-line comb (`bestComb`) for row
lines that print too faint for any per-line threshold, thresholds fitted
to the page (`raiseThresholds`, Otsu) with a tiled retry for pages so
bowed that no single angle squares them, and `-page N` to work from a
page identified elsewhere. Each of those was its own failure with its own
symptom, worked through in
[`docs/werkstattbericht.html`](docs/werkstattbericht.html).

A new run replaces the results of an earlier one for the same issue, but
only those `hexextract` wrote itself and only once the new ones exist. An
issue that fails is reported and makes the exit code 1. `-chain` starts
the solver once before it touches any puzzle; if that fails, nothing is
changed. It removes no puzzle and never overwrites a file edited by hand,
that is one with a comment of its own or with another number of cells than
its header states. Files are replaced as a whole, so an interrupted run
leaves the old one.

In any doubt `-chain` keeps a puzzle that exists and says why. A new one
replaces it only if the solver finds it no worse - not without a solution
or with several where the old one has just one - and if it has every clue
of the old one. A clue may only go if the mask was edited by hand, and only
change if a printed solution says so that the OCR of the page confirms and
that agrees with most of the old digits. A puzzle without any solution,
though, gives way to every one that has just one. So with `-solver ""` or
after a timeout a puzzle with a solution keeps its grid. To have the new one
all the same, delete the `<issue>.txt` that was kept and run `-chain` again;
the version history has the old one.

Phase B pairs each mask with the solution that belongs to it. Elektor
prints a puzzle's solution about two issues later, but the lag varies,
so the pairing is found by *content*: the tesseract reading of a puzzle
identifies its solution by agreement, and the lag learned that way is
applied to the rest. There the solver has to confirm the pairing, but a
wrong one comes out uniquely solvable about once in fifty times, so a
solution that belongs to another puzzle or contradicts the digits that
were read is ruled out. OCR damage in a solution grid is repaired
automatically - misread characters violate the hexadoku constraints, so
the affected cells are blanked and recomputed by the solver, which is
provably correct whenever the remainder is uniquely solvable.

Validation is end-to-end (`validate_elektor.ps1`): every reconstructed
puzzle must be uniquely solvable *and* its solution must equal a
solution actually printed in some issue — or, where none was ever
printed, the prize code the magazine announced for the grey answer cells.
It fails as well if its clues contradict the OCR reading of its own page,
or if two puzzles have the same printed solution.
It covers 110 PDFs; the line it prints today is in *Build and test*
above.

Uniqueness alone is not enough to trust a reconstruction. A faint
printed *solution* grid can lose enough cells to the ink probe to pose as
a puzzle — and then validate, because a subset of the right solution is
uniquely solvable and matches what was printed. Two issues had passed
that way. Real Elektor puzzles hold 104 to 144 clues, so a mask past 160
is now rejected outright.

The July/August double issues are mostly not hexadokus at all, and each
is documented as such in `puzzles/elektor/<issue>.txt`:

| issue | what it prints |
| --- | --- |
| 7-8/2006 | *Alfadoku*, one 25x25 grid over the letters A-Y (solved, see above) |
| 7-8/2007 | *Alphanumski*, one 36x36 grid over 36 symbols (solved, see above) |
| 7-8/2008 | *AlphaSudoku*, 25x25 over 25 symbols (solved, see above) |
| 7-8/2009 | *Hexamurai*, five grids in a pinwheel (solved, see above) |
| 7-8/2010 | *Hexadocube*, six grids on the faces of an unfolded cube |
| 7-8/2011 | *Hexamurai*, five grids in a plus (solved, see above) |
| 3/2011 | *Hexadoku Digest*, needs prize codes from 18 earlier issues |

Two English originals are damaged on archive.org and stay damaged after
re-downloading (6/2011 is mostly null bytes, 12/2014 has a broken xref).
The Dutch edition carries the same puzzle: `Elektuur2011-06.pdf` and
`Elektuur2014-12.pdf` were fetched from the `elektuur-572-2011-6_202005`
and `elektuur-614-2014-12` items and read cleanly.

For anything the automation cannot resolve, `-crops` exports the
detected grids as magnified PNG bands for reading by eye — five issues
were recovered that way, and the masks re-detected afterwards match those
readings cell for cell. `crops.ps1` wraps it and looks the page number up
in `extract.log`:

    .\crops.ps1 2009-01 2009-02 -Bands 8 -Out crops

Read the bands, write the grid into `puzzles/elektor/<issue>.txt` with
the marker `transcribed visually` in a comment line, and check it with
`hexadoku.exe -unique`. Files carrying that marker are never overwritten
by `-chain`. Two independent checks make such a transcription
trustworthy: a genuine magazine puzzle solves with zero branch nodes,
and the clue count should match the geometrically detected mask.

`status_elektor.ps1` prints what exists per issue and how each
reconstructed puzzle fared in validation. See `puzzles/elektor/`.
