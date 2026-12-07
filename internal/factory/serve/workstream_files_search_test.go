package serve

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/pdfx"
)

// textPDF is a one-page PDF whose text layer says words, written the way a
// real PDF writer lays it out, with the xref offsets the parser reads by.
func textPDF(words string) []byte {
	stream := "BT /F1 24 Tf 72 700 Td (" + words + ") Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
		"<< /Length " + strconv.Itoa(len(stream)) + " >>\nstream\n" + stream + "\nendstream",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, body := range objects {
		offsets[i] = out.Len()
		out.WriteString(strconv.Itoa(i+1) + " 0 obj\n" + body + "\nendobj\n")
	}
	xref := out.Len()
	out.WriteString("xref\n0 " + strconv.Itoa(len(objects)+1) + "\n0000000000 65535 f \n")
	for _, o := range offsets {
		out.WriteString(fmt.Sprintf("%010d 00000 n \n", o))
	}
	out.WriteString("trailer\n<< /Size " + strconv.Itoa(len(objects)+1) + " /Root 1 0 R >>\nstartxref\n" + strconv.Itoa(xref) + "\n%%EOF\n")
	return out.Bytes()
}

// SEARCH FINDS AN UPLOAD BY WHAT IT SAYS (live2 E3 F5): a CSV's words and a
// PDF's text layer answer a Files search the way a document's words do, and a
// picture is still found by its name alone.
func TestFilesSearchReadsWhatUploadsSay(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	path := "/v1/workstreams/" + ws.ID + "/files"
	upload := func(name, mime string, data []byte) {
		o.do(t, "santosh", "POST", path, -1, api.FileNew{Kind: "upload", Name: name, Mime: mime, Data: data}, 201, nil)
	}
	upload("pantry-onboarding-survey-nov.csv", "text/csv", []byte("who,said\nana,loved the photo scan\nben,Couldn't find vegetarian filter\n"))
	upload("Freshbite.pdf", "application/pdf", textPDF("Allergen labels on every recipe"))
	upload("shelf.png", "image/png", []byte{0x89, 'P', 'N', 'G', 0, 0, 'l', 'o', 'v', 'e', 'd'})
	o.do(t, "santosh", "POST", path, -1, api.FileNew{Kind: "document", Name: "Notes", BodyMD: "Vegetarian first."}, 201, nil)

	found := func(q string) []string {
		var out api.WorkstreamFiles
		o.do(t, "santosh", "GET", path+"?q="+q, -1, nil, 200, &out)
		names := []string{}
		for _, f := range out.Files {
			names = append(names, f.Name)
		}
		return names
	}
	for q, want := range map[string]string{
		"loved":      "[pantry-onboarding-survey-nov.csv]",
		"vegetarian": "[Notes pantry-onboarding-survey-nov.csv]",
		"allergen":   "[Freshbite.pdf]",
		"freshbite":  "[Freshbite.pdf]",
		"shelf":      "[shelf.png]",
	} {
		if got := fmt.Sprint(found(q)); got != want {
			t.Errorf("searching %q finds %s, want %s", q, got, want)
		}
	}
}

func TestUploadWordCacheKeepsSmallSweepsAndEvictsOldestByBytes(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{config: Config{Store: st}}
	var blobReads atomic.Int32
	stop := store.Observe(func(op string) {
		if op == "upload blob" {
			blobReads.Add(1)
		}
	})
	defer stop()

	t.Run("small sweep", func(t *testing.T) {
		uploads := make([]factory.UploadBlob, 513)
		for i := range uploads {
			uploads[i] = saveSearchUpload(t, st, []byte(fmt.Sprintf("UNIQUE WORDS %d", i)), "text/plain")
		}
		sweep := func() {
			for i, upload := range uploads {
				file := factory.WorkstreamFile{Kind: factory.FileUpload, Upload: &upload}
				if !h.uploadSays(file, fmt.Sprintf("unique words %d", i)) {
					t.Fatalf("upload %d was missing from the word search", i)
				}
			}
		}
		sweep()
		first := blobReads.Load()
		sweep()
		if first != 513 || blobReads.Load()-first != 0 {
			t.Fatalf("first sweep read %d blobs and repeat read %d, want 513 and 0", first, blobReads.Load()-first)
		}
	})

	t.Run("byte turnover", func(t *testing.T) {
		h := &Handler{config: Config{Store: st}}
		const bound, entryCost, wordsMost = 64 << 20, 128, 2 << 20
		const kept = bound / (wordsMost + entryCost)
		uploads := make([]factory.UploadBlob, kept+3)
		data := bytes.Repeat([]byte("a"), wordsMost)
		blobReads.Store(0)
		for i := range uploads {
			copy(data, fmt.Sprintf("row %02d", i))
			uploads[i] = saveSearchUpload(t, st, data, "text/plain")
			if words := h.uploadText(&uploads[i]); len(words) != wordsMost {
				t.Fatalf("upload %d kept %d bytes", i, len(words))
			}
			var remembered int
			for _, words := range h.uploadWords.words {
				remembered += entryCost + len(words)
			}
			if remembered > bound {
				t.Fatalf("upload %d left %d remembered bytes above %d", i, remembered, bound)
			}
		}
		if first := blobReads.Load(); first != int32(len(uploads)) || len(h.uploadWords.words) != kept {
			t.Fatalf("sweep read %d blobs and kept %d entries, want %d and %d", first, len(h.uploadWords.words), len(uploads), kept)
		}
		for i := 3; i < len(uploads); i++ {
			h.uploadText(&uploads[i])
		}
		if reads := blobReads.Load(); reads != int32(len(uploads)) {
			t.Fatalf("the %d retained uploads were reread: %d reads", kept, reads-int32(len(uploads)))
		}
		for i := range 3 {
			h.uploadText(&uploads[i])
		}
		if reads := blobReads.Load(); reads != int32(len(uploads)+3) {
			t.Fatalf("oldest uploads were reread %d times, want 3", reads-int32(len(uploads)))
		}
	})
}

func TestUploadWordCacheCoalescesOneColdPDF(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	upload := saveSearchUpload(t, st, textPDF("Shared PDF Words"), "application/pdf")
	want := legacyUploadWords(st, &upload)
	if !strings.Contains(want, "shared pdf words") {
		t.Fatalf("the PDF fixture has no searchable text: %q", want)
	}
	var reads, extracts atomic.Int32
	h := &Handler{config: Config{Store: st}}
	h.uploadWords.extractPDF = func(path string) (string, error) {
		extracts.Add(1)
		return pdfx.Extract(path)
	}
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		stop := store.Observe(func(op string) {
			if op == "upload blob" {
				reads.Add(1)
				<-release
			}
		})
		defer stop()
		result := make(chan string, 2)
		go func() { result <- h.uploadText(&upload) }()
		synctest.Wait()
		go func() { result <- h.uploadText(&upload) }()
		// The first read cannot finish before the second search is waiting.
		synctest.Wait()
		close(release)
		for range 2 {
			if got := <-result; got != want {
				t.Errorf("PDF search words = %q, want %q", got, want)
			}
		}
	})
	if reads.Load() != 1 || extracts.Load() != 1 {
		t.Fatalf("two cold PDF searches read %d blobs and extracted %d PDFs, want 1 each", reads.Load(), extracts.Load())
	}
}

func TestUploadWordCacheMatchesLegacyWordsAndRemembersEmptyResults(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{config: Config{Store: st}}
	for _, tc := range []struct {
		name, mime string
		data       []byte
	}{
		{"text", "text/plain", []byte("Hello, CAFÉ")},
		{"invalid UTF-8", "text/plain", []byte{'a', 0xff}},
		{"NUL", "text/plain", []byte{'a', 0, 'b'}},
		{"empty", "text/plain", []byte{}},
		{"whitespace", "text/plain", []byte("  \r\n")},
		{"PDF prefix", "application/octet-stream", textPDF("Mixed CASE from the PDF")},
		{"PDF MIME", "application/pdf", []byte("this looks like plain text")},
		{"wordless PDF", "application/pdf", textPDF(" ")},
		{"UTF-8 cut", "text/plain", []byte(strings.Repeat("a", (2<<20)-1) + "é tail")},
		{"unreadable", "text/plain", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upload := factory.UploadBlob{Blob: strings.Repeat("f", 64), Mime: tc.mime}
			if tc.data != nil {
				upload = saveSearchUpload(t, st, tc.data, tc.mime)
			}
			want := legacyUploadWords(st, &upload)
			var reads atomic.Int32
			stop := store.Observe(func(op string) {
				if op == "upload blob" {
					reads.Add(1)
				}
			})
			defer stop()
			for range 2 {
				if got := h.uploadText(&upload); got != want {
					t.Fatalf("cached words differ from the original (%d versus %d bytes)", len(got), len(want))
				}
			}
			if reads.Load() != 1 {
				t.Fatalf("read the same blob %d times", reads.Load())
			}
		})
	}
}

func saveSearchUpload(t *testing.T, st *store.Store, data []byte, mime string) factory.UploadBlob {
	t.Helper()
	sha, err := st.PutBlob(data)
	if err != nil {
		t.Fatal(err)
	}
	return factory.UploadBlob{Blob: sha, Mime: mime, Size: int64(len(data))}
}

// legacyUploadWords keeps the original extraction and word limit together so
// the cache tests can compare with the previous search text.
func legacyUploadWords(st *store.Store, u *factory.UploadBlob) string {
	data, err := st.Blob(u.Blob)
	if err != nil {
		return ""
	}
	var words string
	if bytes.HasPrefix(data, []byte("%PDF-")) || u.Mime == "application/pdf" {
		path, err := st.BlobPath(u.Blob)
		if err != nil {
			return ""
		}
		words, err = pdfx.Extract(path)
		if err != nil {
			return ""
		}
	} else {
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return ""
		}
		words = string(data)
	}
	const most = 2 << 20
	if len(words) > most {
		end := most
		for end > 0 && !utf8.RuneStart(words[end]) {
			end--
		}
		words = words[:end]
	}
	return strings.ToLower(words)
}
