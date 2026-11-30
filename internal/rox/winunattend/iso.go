package winunattend

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
)

// File is one file at the root of an answer ISO.
type File struct {
	Name string
	Data []byte
}

const sector = 2048

// BuildISO writes an ISO 9660 image with Joliet names holding files in its root directory.
// Windows Setup reads the Joliet tree, so autounattend.xml keeps its long, lowercase name;
// the primary tree carries 8.3 names for readers without Joliet. Only a flat root is
// supported, which is all an answer disc needs. The image is the same for the same input.
func BuildISO(w io.Writer, volume string, files []File, when time.Time) error {
	if len(files) == 0 {
		return errors.New("an answer ISO needs at least one file")
	}
	files = append([]File(nil), files...)
	sort.Slice(files, func(i, j int) bool { return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name) })
	primary := make([]string, len(files))
	seen := map[string]string{}
	for i, f := range files {
		if f.Name == "" || strings.ContainsAny(f.Name, `/\:`) || len(f.Name) > 64 {
			return fmt.Errorf("invalid answer ISO file name %q", f.Name)
		}
		primary[i] = shortName(f.Name)
		if other, ok := seen[primary[i]]; ok {
			return fmt.Errorf("%q and %q both shorten to %s", other, f.Name, primary[i])
		}
		seen[primary[i]] = f.Name
	}
	joliet := make([]string, len(files))
	for i, f := range files {
		joliet[i] = f.Name
	}

	// Layout: system area 0-15, PVD 16, Joliet SVD 17, terminator 18, path tables 19-22,
	// then the two root directories, then each file starting on its own sector.
	const pathL, pathM, jpathL, jpathM = 19, 20, 21, 22
	rootLBA := uint32(23)
	rootSize := dirSize(primary, false)
	jrootLBA := rootLBA + sectors(rootSize)
	jrootSize := dirSize(joliet, true)
	next := jrootLBA + sectors(jrootSize)
	extents := make([]uint32, len(files))
	for i, f := range files {
		extents[i] = next
		next += sectors(uint32(len(f.Data)))
	}
	total := next

	img := make([]byte, int(total)*sector)
	stamp := dirDate(when)
	put := func(lba uint32, data []byte) { copy(img[int(lba)*sector:], data) }

	put(16, volumeDescriptor(1, volume, total, rootLBA, rootSize, pathL, pathM, false, when))
	put(17, volumeDescriptor(2, volume, total, jrootLBA, jrootSize, jpathL, jpathM, true, when))
	put(18, append([]byte{255}, "CD001\x01"...))
	put(pathL, pathTable(rootLBA, binary.LittleEndian))
	put(pathM, pathTable(rootLBA, binary.BigEndian))
	put(jpathL, pathTable(jrootLBA, binary.LittleEndian))
	put(jpathM, pathTable(jrootLBA, binary.BigEndian))
	put(rootLBA, directory(rootLBA, rootSize, primary, extents, files, false, stamp))
	put(jrootLBA, directory(jrootLBA, jrootSize, joliet, extents, files, true, stamp))
	for i, f := range files {
		put(extents[i], f.Data)
	}
	_, err := w.Write(img)
	return err
}

func sectors(n uint32) uint32 { return max(1, (n+sector-1)/sector) }

// shortName is an ISO 9660 level 1 name: 8.3, uppercase d-characters, version 1.
func shortName(name string) string {
	clean := func(s string, n int) string {
		var b strings.Builder
		for _, r := range strings.ToUpper(s) {
			if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
				b.WriteRune(r)
			} else {
				b.WriteByte('_')
			}
		}
		out := b.String()
		if len(out) > n {
			out = out[:n]
		}
		return out
	}
	base, ext := name, ""
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		base, ext = name[:i], name[i+1:]
	}
	return clean(base, 8) + "." + clean(ext, 3) + ";1"
}

func ucs2(s string) []byte {
	var b bytes.Buffer
	for _, u := range utf16.Encode([]rune(s)) {
		_ = binary.Write(&b, binary.BigEndian, u)
	}
	return b.Bytes()
}

func identifier(name string, joliet bool) []byte {
	if joliet {
		return ucs2(name)
	}
	return []byte(name)
}

func recordLen(idLen int) int {
	n := 33 + idLen
	if n%2 == 1 {
		n++
	}
	return n
}

// dirSize is the root directory's size in bytes: whole sectors, as records can't straddle one.
func dirSize(names []string, joliet bool) uint32 {
	used, secs := 2*34, 1
	for _, n := range names {
		l := recordLen(len(identifier(n, joliet)))
		if used+l > sector {
			secs++
			used = 0
		}
		used += l
	}
	return uint32(secs * sector)
}

func both32(b []byte, v uint32) {
	binary.LittleEndian.PutUint32(b, v)
	binary.BigEndian.PutUint32(b[4:], v)
}

func both16(b []byte, v uint16) {
	binary.LittleEndian.PutUint16(b, v)
	binary.BigEndian.PutUint16(b[2:], v)
}

func dirDate(t time.Time) []byte {
	t = t.UTC()
	return []byte{byte(t.Year() - 1900), byte(t.Month()), byte(t.Day()), byte(t.Hour()), byte(t.Minute()), byte(t.Second()), 0}
}

func record(id []byte, lba, size uint32, dir bool, stamp []byte) []byte {
	r := make([]byte, recordLen(len(id)))
	r[0] = byte(len(r))
	both32(r[2:], lba)
	both32(r[10:], size)
	copy(r[18:], stamp)
	if dir {
		r[25] = 2
	}
	both16(r[28:], 1)
	r[32] = byte(len(id))
	copy(r[33:], id)
	return r
}

func directory(lba, size uint32, names []string, extents []uint32, files []File, joliet bool, stamp []byte) []byte {
	out := make([]byte, size)
	pos := 0
	add := func(r []byte) {
		if pos%sector+len(r) > sector {
			pos += sector - pos%sector
		}
		copy(out[pos:], r)
		pos += len(r)
	}
	add(record([]byte{0}, lba, size, true, stamp))
	add(record([]byte{1}, lba, size, true, stamp))
	for i, n := range names {
		add(record(identifier(n, joliet), extents[i], uint32(len(files[i].Data)), false, stamp))
	}
	return out
}

func pathTable(rootLBA uint32, order binary.ByteOrder) []byte {
	t := make([]byte, 10)
	t[0] = 1
	order.PutUint32(t[2:], rootLBA)
	order.PutUint16(t[6:], 1)
	return t
}

func volumeDate(t time.Time) []byte {
	if t.IsZero() {
		return append([]byte(strings.Repeat("0", 16)), 0)
	}
	return append([]byte(t.UTC().Format("20060102150405")+"00"), 0)
}

func volumeDescriptor(kind byte, volume string, total, rootLBA, rootSize, pathL, pathM uint32, joliet bool, when time.Time) []byte {
	d := make([]byte, sector)
	d[0] = kind
	copy(d[1:], "CD001")
	d[6] = 1
	text := func(off, n int, s string) {
		var b []byte
		if joliet {
			b = ucs2(s)
			for len(b) < n {
				b = append(b, 0, ' ')
			}
		} else {
			b = []byte(strings.ToUpper(s) + strings.Repeat(" ", n))
		}
		copy(d[off:off+n], b[:n])
	}
	vol := shortVolume(volume)
	text(8, 32, "")
	text(40, 32, vol)
	both32(d[80:], total)
	if joliet {
		copy(d[88:], "%/E") // UCS-2 level 3
	}
	both16(d[120:], 1)
	both16(d[124:], 1)
	both16(d[128:], sector)
	both32(d[132:], 10)
	binary.LittleEndian.PutUint32(d[140:], pathL)
	binary.BigEndian.PutUint32(d[148:], pathM)
	copy(d[156:], record([]byte{0}, rootLBA, rootSize, true, dirDate(when)))
	text(190, 128, "")
	text(318, 128, "")
	text(446, 128, "")
	text(574, 128, "ROX")
	text(702, 37, "")
	text(739, 37, "")
	text(776, 37, "")
	copy(d[813:], volumeDate(when))
	copy(d[830:], volumeDate(when))
	copy(d[847:], volumeDate(time.Time{}))
	copy(d[864:], volumeDate(time.Time{}))
	d[881] = 1
	return d
}

func shortVolume(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if len(out) > 16 { // Joliet's volume id is 16 UCS-2 characters.
		out = out[:16]
	}
	return out
}
