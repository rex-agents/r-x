package rux

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Attachments: any file can go with a user message (POST /api/threads/{id}/messages "files").
// The server checks them, keeps a copy in the thread's shared files (so the apps can show and
// link them), and hands them to the runner. The runner saves every one into the guest
// (STATE/attachments) and tells the agent where, with name, type and size, so it reads them with
// its own tools. Claude Code also gets images inline as image blocks, and small PDFs as document
// blocks; nothing else is inlined, and the other engines (Codex, the rux harness) take the text
// only, so for them the saved paths are the attachment.
const (
	maxAttachments     = 10            // per message
	maxAttachmentBytes = maxAssetBytes // per file (25 MB): the same cap as a shared file
	maxAttachmentTotal = 50 << 20      // per message, all files together
	maxInlineImage     = 5 << 20       // the Messages API's limit for one image
	maxInlinePDF       = 10 << 20      // larger PDFs go by path only
	maxInlineTotal     = 20 << 20      // inline bytes per message, so the stdin line stays modest
	// maxMessageBody is the JSON body of POST .../messages: the files as base64, and the text.
	maxMessageBody = maxAttachmentTotal/3*4 + 8<<20
)

// inlineImageTypes are the image types Claude takes inline.
var inlineImageTypes = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// isInlineImage reports whether f is an image Claude can take inline: a type it supports
// whose bytes are that type, under the API's size limit.
func (f attachment) isInlineImage() bool {
	if _, ok := inlineImageTypes[f.Mime]; !ok || len(f.Data) > maxInlineImage {
		return false
	}
	return http.DetectContentType(f.Data) == f.Mime
}

func (f attachment) isPDF() bool {
	return f.Mime == "application/pdf" && strings.HasPrefix(string(f.Data), "%PDF-")
}

// attachmentMime is the type a file attachment is recorded with: the one the client gave when it
// looks like a MIME type, else the extension's, else a sniff of the bytes.
func attachmentMime(name, given string, data []byte) string {
	if t, _, err := mime.ParseMediaType(given); err == nil && strings.Contains(t, "/") && t != "application/octet-stream" {
		return t
	}
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); t != "" {
		t, _, _ = mime.ParseMediaType(t)
		return t
	}
	t, _, _ := mime.ParseMediaType(http.DetectContentType(data))
	return cmpOr(t, "application/octet-stream")
}

// checkAttachments decodes and checks a message's files: at most maxAttachments, each under
// maxAttachmentBytes, maxAttachmentTotal together. Names are sanitised (no directories);
// images keep a matching extension.
func checkAttachments(in []struct{ Name, Mime, Data string }) ([]attachment, error) {
	if len(in) > maxAttachments {
		return nil, fmt.Errorf("at most %d attachments per message", maxAttachments)
	}
	var out []attachment
	total := 0
	for _, f := range in {
		data, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil {
			return nil, fmt.Errorf("bad data for %s", cmpOr(f.Name, "an attachment"))
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("%s is empty", cmpOr(f.Name, "an attachment"))
		}
		if len(data) > maxAttachmentBytes {
			return nil, fmt.Errorf("%s is %s; each attachment must be under %s", cmpOr(f.Name, "an attachment"), fmtBytes(int64(len(data))), fmtBytes(maxAttachmentBytes))
		}
		if total += len(data); total > maxAttachmentTotal {
			return nil, fmt.Errorf("the attachments are over %s together", fmtBytes(maxAttachmentTotal))
		}
		mt := attachmentMime(f.Name, f.Mime, data)
		name := safeAssetName(cmpOr(f.Name, map[bool]string{true: "image", false: "file"}[strings.HasPrefix(mt, "image/")]))
		if ext, ok := inlineImageTypes[mt]; ok && !strings.HasSuffix(strings.ToLower(name), ext) && !(ext == ".jpg" && strings.HasSuffix(strings.ToLower(name), ".jpeg")) {
			name = strings.TrimSuffix(name, filepath.Ext(name)) + ext
		}
		out = append(out, attachment{Name: name, Mime: mt, Data: data})
	}
	return out, nil
}

// attachmentRefs is what the apps show of a message's attachments: the images' URLs (shown
// inline, as before) and the other files as {name, mime, size, url} chips.
func attachmentRefs(files []attachment) (images []string, others []map[string]any) {
	for _, f := range files {
		if _, ok := inlineImageTypes[f.Mime]; ok {
			images = append(images, f.URL)
			continue
		}
		others = append(others, map[string]any{"name": f.Name, "mime": f.Mime, "size": len(f.Data), "url": f.URL})
	}
	return images, others
}

// attachmentDir is the folder a message's attachments are saved in: one per message (by its
// id, so a retried message reuses it), under STATE/attachments.
func attachmentDir(stateDir, id string) string {
	sub := time.Now().Format("20060102-150405")
	if id = safeAssetName(id); id != "file" {
		sub = id
	}
	return filepath.Join(stateDir, "attachments", sub)
}

// saveAttachment writes f into dir under its sanitised name, adding -2, -3… rather than
// replacing a different file already there.
func saveAttachment(dir string, f attachment) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := safeAssetName(f.Name)
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		p := filepath.Join(dir, name)
		if i > 1 {
			p = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, ext))
		}
		fh, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			if b, rerr := os.ReadFile(p); rerr == nil && bytes.Equal(b, f.Data) {
				return p, nil // the same file (a retried message): keep the one copy
			}
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = fh.Write(f.Data)
		if cerr := fh.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(p)
			return "", err
		}
		return p, nil
	}
	return "", fmt.Errorf("too many files named %s", name)
}

// userContent is the content of the user line the runner writes to the agent: inline blocks
// (images, small PDFs, when inline is set: Claude Code) and the text, with a note of where
// every attachment was saved in dir (attachmentDir: a folder per message).
func userContent(dir, text string, files []attachment, inline bool) []any {
	if len(files) == 0 {
		return []any{map[string]any{"type": "text", "text": text}}
	}
	var content []any
	var lines []string
	budget := maxInlineTotal
	for _, f := range files {
		p, err := saveAttachment(dir, f)
		how := ""
		switch {
		case inline && f.isInlineImage() && len(f.Data) <= budget:
			budget -= len(f.Data)
			content = append(content, map[string]any{"type": "image", "source": map[string]any{
				"type": "base64", "media_type": f.Mime, "data": base64.StdEncoding.EncodeToString(f.Data)}})
			how = "; shown to you above as an image"
		case inline && f.isPDF() && len(f.Data) <= maxInlinePDF && len(f.Data) <= budget:
			budget -= len(f.Data)
			content = append(content, map[string]any{"type": "document", "title": f.Name, "source": map[string]any{
				"type": "base64", "media_type": "application/pdf", "data": base64.StdEncoding.EncodeToString(f.Data)}})
			how = "; shown to you above as a document"
		}
		desc := fmt.Sprintf("%s (%s, %s%s)", f.Name, cmpOr(f.Mime, "application/octet-stream"), fmtBytes(int64(len(f.Data))), how)
		if err != nil {
			lines = append(lines, "- "+desc+": couldn't be saved: "+err.Error())
		} else {
			lines = append(lines, "- "+p+": "+desc)
		}
	}
	what := "a file"
	if len(files) > 1 {
		what = fmt.Sprintf("%d files", len(files))
	}
	note := "(The user attached " + what + ", saved on this machine:\n" + strings.Join(lines, "\n") + "\nRead them with your tools as needed.)"
	content = append(content, map[string]any{"type": "text", "text": strings.TrimSpace(text + "\n\n" + note)})
	return content
}
