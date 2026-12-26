package pdftext

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
)

// Output is where an extraction tool writes its puzzle: the -o and -force
// options the three of them share.
type Output struct {
	path  *string
	force *bool
}

// OutputFlags declares -o and -force.
func OutputFlags() Output {
	return Output{
		path:  flag.String("o", "", "write the puzzle here (default: stdout)"),
		force: flag.Bool("force", false, "with -o: replace an existing file"),
	}
}

// Write prints the text or writes it to the file. The files in the archive
// carry lines added by hand - the grey cells, the announced code, remarks -
// that no page yields again, so an existing one is only replaced if the
// caller insists.
func (o Output) Write(text string) error {
	if *o.path == "" {
		fmt.Print(text)
		return nil
	}
	mode := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if *o.force {
		mode = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(*o.path, mode, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s exists and may hold lines added by hand; write to another file, or replace it with -force", *o.path)
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}
