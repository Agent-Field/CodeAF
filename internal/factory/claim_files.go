package factory

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // a screenshot's dimensions are read from its header
	_ "image/jpeg" // a screenshot's dimensions are read from its header
	_ "image/png"  // a screenshot's dimensions are read from its header
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ── A CLAIM'S FILES ─────────────────────────────────────────────────────────
//
// A proof claim shown by a screenshot, a log or a recording names the files
// its evidence produced (stage_result's claims[].files). The step's door
// reads each one here, inside the step's own checkout or scratch folder, and
// the runner keeps its bytes with the job, content-addressed by [ClaimFile.ID],
// so the file outlives the checkout and a person can open it from the proof.
//
// THE MEDIA IS THE BYTES'. A file's name is the step's to choose and says
// nothing a reader can trust, so its type is sniffed from what it holds and
// an image's size is read from its own header.

// ClaimFileMost is the largest file a claim may carry, and ClaimFilesMost the
// most files one claim may name. The manual quotes both
// (internal/manual/chat/factory-stage-conversations.md).
const (
	ClaimFileMost  = 8 << 20
	ClaimFilesMost = 6
)

// ClaimFileMostWords is [ClaimFileMost] as a person and a model read it.
var ClaimFileMostWords = strconv.Itoa(ClaimFileMost>>20) + " MB"

// ClaimFile is one file a claim's evidence produced, as the job keeps it.
type ClaimFile struct {
	// ID is the sha256 of the file's bytes, in hex: the name its bytes are
	// kept under and the one a reader asks for them by.
	ID string
	// Name is the file's base name as the step left it.
	Name string
	// Media is the MIME type sniffed from the bytes.
	Media string
	Size  int64
	// Width and Height are an image's, from its header; zero when unknown.
	Width  int `json:",omitempty"`
	Height int `json:",omitempty"`
	// Source is the path the step named, read by the step's door on the
	// runner's machine and never kept: a path there means nothing anywhere else.
	Source string `json:"-"`
}

// Same says c and o are the same claim, files and all. A claim is not
// comparable with == because it carries its files.
func (c Claim) Same(o Claim) bool {
	if !slices.Equal(c.Files, o.Files) {
		return false
	}
	c.Files, o.Files = nil, nil
	return reflect.DeepEqual(c, o)
}

// claimFileID is the shape of a [ClaimFile.ID].
var claimFileID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidClaimFileID says id is a kept file's name and nothing else: a path
// built from it cannot leave the folder it is kept in.
func ValidClaimFileID(id string) bool { return claimFileID.MatchString(id) }

// ReadClaimFile reads the file at path for a claim, with its description.
// areas are the step's own folders, its checkout first: a relative path is
// the checkout's, and an absolute one must lie inside one of them. A path that
// leaves them, by `..` or through a link, is refused, as are a missing file, a
// folder and a file over [ClaimFileMost]. Each error says what to put right.
func ReadClaimFile(areas []string, path string) (ClaimFile, []byte, error) {
	named := strings.TrimSpace(path)
	if named == "" {
		return ClaimFile{}, nil, errors.New("a claim's file names no file")
	}
	full := named
	if !filepath.IsAbs(full) {
		if len(areas) == 0 || areas[0] == "" {
			return ClaimFile{}, nil, fmt.Errorf("%s is relative and this step has no checkout; name it by its absolute path in the scratch folder", named)
		}
		full = filepath.Join(areas[0], full)
	}
	full = filepath.Clean(full)
	outside := fmt.Errorf("%s is outside this step's checkout and scratch folder; save evidence there and name that file", named)
	if !insideAny(areas, full, false) {
		return ClaimFile{}, nil, outside
	}
	real, err := filepath.EvalSymlinks(full)
	if errors.Is(err, os.ErrNotExist) {
		return ClaimFile{}, nil, fmt.Errorf("there is no file at %s; name a file the evidence actually produced", named)
	}
	if err != nil {
		return ClaimFile{}, nil, fmt.Errorf("%s cannot be read: %v", named, err)
	}
	if !insideAny(areas, real, true) {
		return ClaimFile{}, nil, outside
	}
	f, err := os.Open(real)
	if err != nil {
		return ClaimFile{}, nil, fmt.Errorf("%s cannot be read: %v", named, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return ClaimFile{}, nil, fmt.Errorf("%s cannot be read: %v", named, err)
	}
	if !info.Mode().IsRegular() {
		return ClaimFile{}, nil, fmt.Errorf("%s is not a file; name the file itself", named)
	}
	tooBig := fmt.Errorf("%s is over the %s limit for a claim's file; keep a smaller one, such as a cropped screenshot or the log's relevant part", named, ClaimFileMostWords)
	if info.Size() > ClaimFileMost {
		return ClaimFile{}, nil, tooBig
	}
	// The file may grow between the look and the read; the read is bounded too.
	data, err := io.ReadAll(io.LimitReader(f, ClaimFileMost+1))
	if err != nil {
		return ClaimFile{}, nil, fmt.Errorf("%s cannot be read: %v", named, err)
	}
	if len(data) > ClaimFileMost {
		return ClaimFile{}, nil, tooBig
	}
	return DescribeClaimFile(filepath.Base(full), data), data, nil
}

// DescribeClaimFile is the description of data kept under name: its content
// id, its sniffed media and, for an image whose header says so, its size.
func DescribeClaimFile(name string, data []byte) ClaimFile {
	sum := sha256.Sum256(data)
	file := ClaimFile{ID: hex.EncodeToString(sum[:]), Name: name, Media: http.DetectContentType(data), Size: int64(len(data))}
	if strings.HasPrefix(file.Media, "image/") {
		if config, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
			file.Width, file.Height = config.Width, config.Height
		}
	}
	return file
}

// insideAny says path lies within one of areas. resolved compares against the
// areas' own real paths, for a path whose links are already resolved.
func insideAny(areas []string, path string, resolved bool) bool {
	for _, area := range areas {
		if strings.TrimSpace(area) == "" {
			continue
		}
		root := filepath.Clean(area)
		if resolved {
			real, err := filepath.EvalSymlinks(root)
			if err != nil {
				continue
			}
			root = real
		}
		if rel, err := filepath.Rel(root, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return true
		}
	}
	return false
}

// KeepHeldClaimFiles takes out of a report's claims every file whose bytes
// held says the job does not keep. A FILE A READER IS SHOWN ALWAYS OPENS: a
// worker hands the bytes over before the report that names them, and one it
// could not hand over is not named at all. Nothing the report shares with
// another value is written through: a changed claim list, result or pipeline
// is the report's own copy.
func KeepHeldClaimFiles(r *RunReport, held func(id string) bool) {
	r.Claims = keepHeldFiles(r.Claims, held)
	for i := range r.Stages {
		if res := r.Stages[i].Result; res != nil {
			if claims := keepHeldFiles(res.Claims, held); !sameSlice(claims, res.Claims) {
				own := *res
				own.Claims = claims
				r.Stages[i].Result = &own
			}
		}
	}
	if p := r.Pipeline; p != nil {
		var phases []Phase
		for i, ph := range p.Phases {
			if ph.Result == nil {
				continue
			}
			if claims := keepHeldFiles(ph.Result.Claims, held); !sameSlice(claims, ph.Result.Claims) {
				if phases == nil {
					phases = slices.Clone(p.Phases)
				}
				own := *ph.Result
				own.Claims = claims
				phases[i].Result = &own
			}
		}
		if phases != nil {
			own := *p
			own.Phases = phases
			r.Pipeline = &own
		}
	}
}

// keepHeldFiles is claims with only their held files: claims itself when
// every file is held, a copy otherwise.
func keepHeldFiles(claims []Claim, held func(id string) bool) []Claim {
	var out []Claim
	for i, c := range claims {
		if !slices.ContainsFunc(c.Files, func(f ClaimFile) bool { return !ValidClaimFileID(f.ID) || !held(f.ID) }) {
			continue
		}
		if out == nil {
			out = slices.Clone(claims)
		}
		out[i].Files = slices.DeleteFunc(slices.Clone(c.Files), func(f ClaimFile) bool { return !ValidClaimFileID(f.ID) || !held(f.ID) })
	}
	if out == nil {
		return claims
	}
	return out
}

// ClaimFileIDs is every file id a report's claims name, each once.
func ClaimFileIDs(r RunReport) []string {
	var ids []string
	add := func(claims []Claim) {
		for _, c := range claims {
			for _, f := range c.Files {
				if !slices.Contains(ids, f.ID) {
					ids = append(ids, f.ID)
				}
			}
		}
	}
	add(r.Claims)
	for _, s := range r.Stages {
		if s.Result != nil {
			add(s.Result.Claims)
		}
	}
	if r.Pipeline != nil {
		for _, ph := range r.Pipeline.Phases {
			if ph.Result != nil {
				add(ph.Result.Claims)
			}
		}
	}
	return ids
}

func sameSlice(a, b []Claim) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}
