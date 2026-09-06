Projektumzug auf eine zweite Maschine
=====================================

Stand: 2026-09-06. Ausgangsmaschine `C:\dev\hexadoku` auf Windows 11 Pro,
Intel i7-1365U. Zielmaschine: Windows 11 PC, AMD Ryzen 5 5600X.

Diese Datei liegt in `docs/` (nicht `doc/`) neben den übrigen
Projektseiten. Sie beschreibt nur den Umzug; was das Projekt *tut*, steht
in `README.md`, warum es so gebaut ist, in `docs/werkstattbericht.html`.


1. Kurzcheckliste
-----------------

1. Offene Änderungen committen und pushen (Abschnitt 2) — sonst bleibt die
   halbe laufende Arbeit zurück.
2. Werkzeuge per winget installieren (Abschnitt 3).
3. `git clone https://github.com/jaui/hexadoku.git C:\dev\hexadoku`.
4. Hartkodierte Pfade in den zwei PowerShell-Skripten anpassen (Abschnitt 4).
5. `elektor_pdfs\` herüberkopieren, 2,2 GB (Abschnitt 5) — für Solver,
   Tests und Validierung *nicht* nötig, für alles am Extraktionspfad schon.
6. Abnahmelauf (Abschnitt 6).
7. Laufzeitzahlen in den Docs neu messen (Abschnitt 7).


2. Was Git mitnimmt und was nicht
---------------------------------

Das Repository ist winzig: 444 Dateien, 211 KiB gepackt, 36 Commits, alles
auf `origin/master` (github.com/jaui/hexadoku). Der komplette Datenbestand,
aus dem der Solver lebt — `puzzles/` mit den 374 Elektor-Dateien — ist
versioniert und kommt mit.

**Nicht** im Repository:

| Pfad | Größe | Ersetzbar durch |
| --- | --- | --- |
| `elektor_pdfs\` | 2,2 GB, 131 PDFs | teils Neu-Download, siehe Abschnitt 5 |
| `*.exe` | — | `go build` |
| `crops\` | — | `.\crops.ps1` |
| `.claude\settings.local.json` | — | entsteht neu; ignoriert über die *globale* Ignore-Datei `C:\Users\jaui\.config\git\ignore`, die es auf der neuen Maschine ebenfalls braucht, sonst taucht die Datei als untracked auf |

**Vor dem Umzug committen und pushen.** Zum Stand dieser Datei liegt
folgende Arbeit nur im Arbeitsverzeichnis:

- `grey.go` (neu) — die grauen Antwortzellen und der vom Heft angekündigte
  Preiscode; dazu die Anbindung in `variant.go` und `murai.go` sowie die
  erweiterte Ausgabe in `validate_elektor.ps1`. Das ist der Prüfstein für
  alle Rätsel ohne gedrucktes Lösungsgitter und produktiv im Einsatz — die
  Validierung meldet damit heute 85 verified.
- `internal/pdftext/block.go` (neu) — gemeinsames Lesen eines Glyphenblocks
  aus der PDF-Textebene; `cmd/alphaextract` und `alpharun.go` sind bereits
  darauf umgestellt und dadurch um rund 140 Zeilen kürzer.
- `cmd/cubeextract\` (neu) — liest den Hexadocube 7-8/2010 aus der
  Textebene der niederländischen Ausgabe. Offene Baustelle.
- `docs/*.html`, `docs/favicon.svg`, `README.md` — Navigationsleiste,
  Favicon und die neu gemessenen Laufzeitzahlen.

`git status` auf der alten Maschine ist die maßgebliche Liste, nicht diese.


3. Werkzeuge
------------

Alles per winget, die Versionen sind die hier erprobten:

    winget install GoLang.Go                          # 1.26.7
    winget install oschwartz10612.Poppler             # 25.07.0
    winget install UB-Mannheim.TesseractOCR           # 5.4.0
    winget install BrechtSanders.WinLibs.POSIX.UCRT   # 15.2.0

- **Go** — `go.mod` fordert 1.26.7, neuer ist in Ordnung. Es gibt **keine
  externen Module**: `go.sum` ist leer, das Projekt benutzt ausschließlich
  die Standardbibliothek, `go build` läuft also offline. Installiert nach
  `C:\Program Files\Go\bin`, das auf der alten Maschine **nicht** im PATH
  frischer Shells lag — prüfen und gegebenenfalls voranstellen.
- **poppler** liefert `pdftoppm` (Seitenrendering) und `pdftotext`
  (Textebene). Winget legt es unter
  `%LOCALAPPDATA%\Microsoft\WinGet\Packages\oschwartz10612.Poppler_*\poppler-<ver>\Library\bin\`
  ab — der Pfad enthält die Version und ändert sich bei jedem Update.
  **Falle:** eine MiKTeX-Installation bringt ein eigenes `pdftoppm` auf den
  PATH, das die benötigten Optionen nicht kennt. Deshalb wird der Pfad in
  den Skripten immer voll ausgeschrieben statt aufgelöst.
- **Tesseract** nur für den OCR-Gegencheck gescannter Ausgaben, Standardpfad
  `C:\Program Files\Tesseract-OCR\tesseract.exe`.
- **WinLibs (g++)** nur für den Referenzbau des alten C++-Solvers:
  `g++ -O2 --std=c++11 cpp/hexadoku.cpp -o cpp/hexadoku_cpp.exe`. Für alles
  andere entbehrlich.

`hexextract.exe` nimmt beide externen Werkzeuge als Flags
(`-pdftoppm`, `-pdftotext`, `-tesseract`); ohne `-tesseract` entfällt nur
der OCR-Gegencheck.


4. Hartkodierte Pfade
---------------------

Drei Stellen tragen absolute Pfade der alten Maschine und müssen angefasst
werden:

| Datei | Zeile | Inhalt |
| --- | --- | --- |
| `crops.ps1` | 8 | `$pp` — pdftoppm |
| `extract_batch.ps1` | 11 | `$pp` — pdftoppm |
| `extract_batch.ps1` | 12 | `$tess` — tesseract |

Dazu das Beispiel in `README.md` Zeile 523, kosmetisch. Im Go-Code steht
kein absoluter Pfad.

`extract_batch.ps1` setzt außerdem `$env:GOMEMLIMIT = "1GiB"` und beendet
jeden Extraktionsprozess nach 90 s — beides Notbremsen gegen einzelne
kaputte PDFs, die den Parser in eine Allokationsschleife treiben. Auf einer
Maschine mit mehr RAM kann man das Limit anheben, aber nicht weglassen.


5. Das PDF-Archiv
-----------------

`elektor_pdfs\` enthält 131 PDFs, 2,2 GB. **Empfehlung: den Ordner direkt
kopieren** (USB, Netzfreigabe, robocopy). Neu herunterladen ist nicht
gleichwertig:

- `elektordl.exe` holt die englischen Ausgaben aus den archive.org-Items
  `ElektorMagazine` und `elektorelectronics20160910`. Das sind die
  restlichen rund 109 Dateien.
- Die 22 `Elektuur*.pdf` (niederländische Ausgabe) stammen aus je einem
  *eigenen* archive.org-Item und werden von `elektordl` **nicht** erfasst.
  Sie sind an mehreren Stellen unverzichtbar: die frühen Jahrgänge (2006ff)
  sind in der englischen Fassung reine Bildscans, die niederländischen
  born-digital; 6/2011 und 12/2014 sind englisch auf archive.org beschädigt.
  Belegte Item-Namen: `elektuur-513-2006-7-8`, `elektuur-561-2010-7-8`,
  `elektuur-572-2011-6_202005`, `elektuur-614-2014-12`; das Muster ist
  `elektuur-<laufende Heftnummer>-<jahr>-<monat>`. Nach dem Download werden
  die Dateien auf `Elektuur<jahr>-<monat>.pdf` umbenannt, damit
  `extract_batch.ps1` den Heftschlüssel erkennt.

Wofür die PDFs gebraucht werden: erneute Extraktion (`extract_batch.ps1`,
`hexextract -chain`), Ausschnitte für die Sichttranskription (`crops.ps1`)
und die offene Cube-Arbeit (`cmd/cubeextract` liest
`Elektuur2010-07_08.pdf`). Solver, `go test` und `validate_elektor.ps1`
laufen ohne sie.


6. Abnahmelauf auf der neuen Maschine
-------------------------------------

    go vet ./...
    go build -o hexadoku.exe .
    go test ./...
    .\hexadoku.exe
    .\validate_elektor.ps1

Sollergebnisse (i7-1365U, zum Vergleich):

| Schritt | erwartete Ausgabe | Dauer hier |
| --- | --- | --- |
| `go test ./...` | `ok hexadoku`, die `cmd/*` ohne Testdateien | 69 s |
| `.\hexadoku.exe` | `solved in ..., 10 branch nodes` | < 1 s |
| `.\validate_elektor.ps1` | `85 verified, 22 unverified, 0 fail, 2 special format` | 18,5 s |

Die Validierungszeile ist die eigentliche Abnahme: sie prüft jedes
rekonstruierte Rätsel auf Eindeutigkeit *und* gegen ein gedrucktes
Lösungsgitter oder den angekündigten Preiscode. Weicht eine der vier Zahlen
ab, ist beim Umzug etwas verlorengegangen.

Die Testsuite verbringt fast ihre ganze Minute mit den drei breiten
Rätseln, die als parallele Subtests laufen — auf sechs echten Kernen darf
das spürbar schneller werden als auf dem 2P/8E-Notebook.


7. Laufzeitzahlen neu messen
----------------------------

Die Docs nennen an mehreren Stellen konkrete Zeiten. Sie sind
maschinenabhängig und gehören nach dem Umzug überprüft; die Knotenzahlen
daneben sind deterministisch und bleiben, was sie sind — sie sind der
eigentliche Beleg, dass nichts kaputt ist.

Aktuelle Referenzwerte, i7-1365U, jeweils bester von fünf Läufen:

| Aufgabe | Zeit | Verzweigungen |
| --- | --- | --- |
| Hexadoku, eingebaut | 27,5 µs | 10 |
| `extra3.txt` (schwerstes Hexadoku) | 2,82 ms | — |
| Hexamurai 7-8/2009, Windrad | 0,81 ms | 65 |
| Hexamurai 7-8/2011, Plus, lösen | 11,0 s | 3 364 151 |
| Hexamurai 7-8/2011, Plus, `-unique` | 10,5 s | 3 370 392 |
| Hexadocube, erzeugt (431 Vorgaben) | 59 ms | 10 844 |
| Penta-Hexadoku, erzeugt (193 Vorgaben) | 9,6 ms | 1 550 |
| Alfadoku 7-8/2006 | 2,5 s | 454 055 |
| ganze Validierung | 18,5 s | — |

Wo diese Zahlen im Text stehen:

| Datei | Zeile(n) |
| --- | --- |
| `README.md` | 70–71, 91–92, 138, 222, 261 |
| `docs/hexamurai.html` | 97, 100, Kolophon |
| `docs/suchbaum.html` | 676, 683, 695–700 |
| `docs/hexadocube.html` | 247 |
| `docs/penta-hexadoku.html` | 185 |
| `docs/werkstattbericht.html` | 441, 522, 1141, 1357, 1372 |

**Messmethode.** Der i7-1365U ist ein Hybridchip aus zwei P- und acht
E-Kernen. Derselbe Lauf schwankte hier um den Faktor zwei, je nachdem, auf
welchem Kerntyp er landete und wie lange die Maschine schon unter Last
stand — das Hexamurai 2011 maß in einer Sitzung 10,5 s, 11,9 s und 16,5 s.
Deshalb: **bester von mindestens fünf Läufen**, für alles unter einer
Sekunde über `-bench N`, darüber über wiederholte Einzelläufe. Der Ryzen 5
5600X hat sechs gleichartige Zen-3-Kerne ohne P/E-Aufteilung; die Messungen
dort sollten deutlich enger streuen, und wenige Läufe genügen. Die alte
Angabe "43 s" für das Hexamurai 2011 war kein langsamerer Code, sondern ein
gedrosselter Lauf.

**Vorher/Nachher-Vergleiche** — etwa um zu belegen, was eine Optimierung
gebracht hat — laufen über ein Wegwerf-Worktree, damit beide Stände
nebeneinander liegen und abwechselnd gemessen werden können:

    git worktree add %TEMP%\hexbase <basis-commit>
    cd %TEMP%\hexbase && go build -o %TEMP%\hexadoku_base.exe .
    git worktree remove --force %TEMP%\hexbase

Das ist die Best-of-3-Methode, die PERF-02 im Werkstattbericht meint.


8. Was offen ist
----------------

- **Hexadocube 7-8/2010** — die Geometrie kann der Solver, das gedruckte
  Rätsel ist noch nicht eingelesen. `cmd/cubeextract` nimmt es aus der
  Textebene der niederländischen Ausgabe in Angriff; es gibt kein
  gedrucktes Lösungsgitter, die Abnahme müsste also über die Eindeutigkeit
  des ganzen Würfels laufen. Siehe `docs/hexadocube.html`.
- **22 unverifizierte Ausgaben** — eindeutig lösbar, aber ohne gedrucktes
  Lösungsgitter und ohne angekündigten Preiscode zum Abgleich.
  `.\status_elektor.ps1` listet auf, was je Heft vorliegt.
- Der Umbau auf `internal/pdftext` ist bei `cmd/alphaextract` fertig;
  `cmd/hexextract` und `cmd/muraiextract` lesen die Textebene noch selbst.


9. Kleinigkeiten
----------------

- **Zeilenenden.** Die Arbeitskopie hier ist LF, Git meldet beim Anfassen
  "LF will be replaced by CRLF". Steht auf der neuen Maschine
  `core.autocrlf=true`, kommt alles als CRLF aus dem Checkout und der erste
  Commit sieht riesig aus. Entweder `core.autocrlf` auf beiden Maschinen
  gleich einstellen oder eine `.gitattributes` mit `* text=auto eol=lf`
  ergänzen.
- **Claude-Code-Projektgedächtnis** liegt außerhalb des Repos unter
  `C:\Users\jaui\.claude\projects\C--dev-hexadoku\memory\` (Werkzeugpfade,
  Messmethodik). Es zieht nicht mit um; wer es behalten will, kopiert den
  Ordner.
- **`docs/` ist die veröffentlichte Seite** (deutsche Projektseiten,
  `index.html` verlinkt alle). `docs/suchbaum.html` will über einen lokalen
  Webserver geöffnet werden, `file://` sperrt Chrome teilweise aus.
