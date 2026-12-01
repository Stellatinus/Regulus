package notify

import (
	"io"
	"mime"
	"mime/quotedprintable"
)

func mimeWordDecoder() mime.WordDecoder { return mime.WordDecoder{} }

func quotedPrintableReader(r io.Reader) io.Reader { return quotedprintable.NewReader(r) }
