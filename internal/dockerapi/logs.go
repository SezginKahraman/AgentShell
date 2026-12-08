package dockerapi

import (
	"encoding/binary"
	"errors"
	"io"
)

// demux Docker'ın TTY'siz log akışını çözer. Her çerçeve 8 baytlık başlıkla başlar: [akış türü, 0, 0, 0,
// uzunluk (big-endian uint32)]. stdout ve stderr çerçevelerinin yükü sırayla w'ye yazılır.
// Akış çerçeve sınırında biterse nil, ortasında biterse io.ErrUnexpectedEOF döner.
func demux(r io.Reader, w io.Writer) error {
	header := make([]byte, 8)
	for {
		if _, err := io.ReadFull(r, header); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		size := int64(binary.BigEndian.Uint32(header[4:8]))
		if _, err := io.CopyN(w, r, size); err != nil {
			if errors.Is(err, io.EOF) {
				return io.ErrUnexpectedEOF
			}
			return err
		}
	}
}
