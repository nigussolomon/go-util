package e2e

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"testing"
)

// putToS3 performs a presigned PUT of the object to MinIO, replicating the signed
// headers so the signature validates.
func putToS3(t *testing.T, uploadURL, contentType string, signedHeaders map[string]any, body []byte) int {
	t.Helper()
	reqObj, err := http.NewRequest(http.MethodPut, uploadURL, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("build PUT: %v", err)
	}
	reqObj.Header.Set("Content-Type", contentType)
	if signedHeaders != nil {
		for k, v := range signedHeaders {
			if s, ok := v.(string); ok {
				reqObj.Header.Set(k, s)
			}
		}
	}
	resp, err := http.DefaultClient.Do(reqObj)
	if err != nil {
		t.Fatalf("PUT to MinIO failed: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// requestUpload asks the demo for a presigned upload URL.
func requestUpload(t *testing.T, token, fileName, mimeType string) (fileID, key, uploadURL string, signedHeaders map[string]any) {
	t.Helper()
	code, m, _ := req(http.MethodPost, "/api/files/upload-url", token,
		fmt.Sprintf(`{"fileName":%q,"mimeType":%q}`, fileName, mimeType))
	if code != http.StatusOK {
		t.Fatalf("upload-url -> %d: %v", code, m)
	}
	data := m["data"].(map[string]any)
	fileID = data["fileId"].(string)
	key = data["key"].(string)
	uploadURL = data["uploadUrl"].(string)
	if h, ok := data["headers"].(map[string]any); ok {
		signedHeaders = h
	}
	return
}

// fullUpload performs upload-url -> PUT to MinIO -> confirm, returning the file id.
func fullUpload(t *testing.T, token, fileName, mimeType string) string {
	t.Helper()
	fileID, key, uploadURL, signed := requestUpload(t, token, fileName, mimeType)
	putStatus := putToS3(t, uploadURL, mimeType, signed, []byte("e2e-binary-content"))
	if putStatus != http.StatusOK {
		t.Fatalf("MinIO PUT -> %d", putStatus)
	}
	code, m, _ := req(http.MethodPost, "/api/files/confirm", token,
		fmt.Sprintf(`{"fileId":%q,"key":%q}`, fileID, key))
	if code != http.StatusOK {
		t.Fatalf("confirm -> %d: %v", code, m)
	}
	return dataID(m)
}

// F1: requesting an upload URL returns a presigned result.
func TestF1_UploadURL(t *testing.T) {
	member := memberToken(t)
	_, _, uploadURL, _ := requestUpload(t, member, "pic.png", "image/png")
	if uploadURL == "" {
		t.Fatalf("uploadUrl empty")
	}
	markPass("F1")
}

// F2: disallowed MIME types are rejected before any upload.
func TestF2_MimeValidation(t *testing.T) {
	member := memberToken(t)
	code, m, _ := req(http.MethodPost, "/api/files/upload-url", member,
		`{"fileName":"x.txt","mimeType":"text/plain"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("disallowed mime -> %d, want 400: %v", code, m)
	}
	if asErr(m).Code != "FILE_INVALID_MIME" {
		t.Errorf("expected FILE_INVALID_MIME, got %q", asErr(m).Code)
	}
	markPass("F2")
}

// F3: the issued upload URL is a usable presigned PUT.
func TestF3_PresignedPut(t *testing.T) {
	member := memberToken(t)
	_, _, uploadURL, signed := requestUpload(t, member, "doc.pdf", "application/pdf")
	status := putToS3(t, uploadURL, "application/pdf", signed, []byte("pdf-bytes"))
	if status != http.StatusOK {
		t.Fatalf("presigned PUT -> %d", status)
	}
	markPass("F3")
}

// F4: confirming the upload finalizes the record.
func TestF4_Confirm(t *testing.T) {
	member := memberToken(t)
	id := fullUpload(t, member, "pic.png", "image/png")
	if id == "" {
		t.Fatalf("confirm did not return a file id")
	}
	markPass("F4")
}

// F5: listing files returns a paginated array.
func TestF5_List(t *testing.T) {
	member := memberToken(t)
	fullUpload(t, member, "a.png", "image/png")
	code, m, _ := req(http.MethodGet, "/api/files", member, "")
	if code != http.StatusOK {
		t.Fatalf("list files -> %d: %v", code, m)
	}
	if _, ok := m["data"].([]any); !ok {
		t.Errorf("files data not array: %#v", m["data"])
	}
	markPass("F5")
}

// F5b: /mine returns only the caller's files.
func TestF5b_Mine(t *testing.T) {
	member := memberToken(t)
	id := fullUpload(t, member, "mine.png", "image/png")
	code, m, _ := req(http.MethodGet, "/api/files/mine", member, "")
	if code != http.StatusOK {
		t.Fatalf("list mine -> %d: %v", code, m)
	}
	found := false
	for _, f := range m["data"].([]any) {
		if str(f.(map[string]any), "id") == id {
			found = true
		}
	}
	if !found {
		t.Errorf("uploaded file not in /mine: %#v", m["data"])
	}
	markPass("F5b")
}

// F6: a download URL is issued for an existing file.
func TestF6_DownloadURL(t *testing.T) {
	member := memberToken(t)
	id := fullUpload(t, member, "dl.png", "image/png")
	code, m, _ := req(http.MethodGet, "/api/files/"+id+"/download", member, "")
	if code != http.StatusOK {
		t.Fatalf("download url -> %d: %v", code, m)
	}
	downloadURL, ok := m["data"].(map[string]any)["downloadUrl"].(string)
	if !ok || downloadURL == "" {
		t.Errorf("downloadUrl missing: %#v", m["data"])
	}
	markPass("F6")
}

// F7: fetch a file's metadata.
func TestF7_GetFile(t *testing.T) {
	member := memberToken(t)
	id := fullUpload(t, member, "g.png", "image/png")
	code, m, _ := req(http.MethodGet, "/api/files/"+id, member, "")
	if code != http.StatusOK {
		t.Fatalf("get file -> %d: %v", code, m)
	}
	if dataID(m) != id {
		t.Errorf("get returned wrong file: %#v", m["data"])
	}
	markPass("F7")
}

// F8: update a file's description/tags.
func TestF8_UpdateFile(t *testing.T) {
	member := memberToken(t)
	id := fullUpload(t, member, "u.png", "image/png")
	code, m, _ := req(http.MethodPatch, "/api/files/"+id, member, `{"description":"hello"}`)
	if code != http.StatusOK {
		t.Fatalf("update file -> %d: %v", code, m)
	}
	if dataStr(m, "description") != "hello" {
		t.Errorf("description not updated: %#v", m["data"])
	}
	markPass("F8")
}

// F9: delete a file; then it is gone.
func TestF9_DeleteFile(t *testing.T) {
	member := memberToken(t)
	id := fullUpload(t, member, "d.png", "image/png")
	code, m, _ := req(http.MethodDelete, "/api/files/"+id, member, "")
	if code != http.StatusOK {
		t.Fatalf("delete file -> %d: %v", code, m)
	}
	gc, _, _ := req(http.MethodGet, "/api/files/"+id, member, "")
	if gc != http.StatusNotFound {
		t.Errorf("file still present after delete: %d", gc)
	}
	markPass("F9")
}

// F10: a non-owner cannot delete another user's file (indistinguishable 404).
func TestF10_OwnershipDeny(t *testing.T) {
	owner := memberToken(t)
	other := memberToken(t)
	id := fullUpload(t, owner, "secret.png", "image/png")
	code, m, _ := req(http.MethodDelete, "/api/files/"+id, other, "")
	if code != http.StatusNotFound {
		t.Fatalf("non-owner delete -> %d, want 404: %v", code, m)
	}
	markPass("F10")
}

// F11/F12: read ownership is enforced on file listing and download URLs.
func TestF11_ReadOwnership(t *testing.T) {
	owner := memberToken(t)
	other := memberToken(t)
	id := fullUpload(t, owner, "private.png", "image/png")

	code, m, _ := req(http.MethodGet, "/api/files", other, "")
	if code != http.StatusOK {
		t.Fatalf("other user list -> %d: %v", code, m)
	}
	for _, raw := range m["data"].([]any) {
		if str(raw.(map[string]any), "id") == id {
			t.Fatalf("other user sees owner's file in list: %#v", m["data"])
		}
	}
	code, m, _ = req(http.MethodGet, "/api/files/"+id+"/download", other, "")
	if code != http.StatusNotFound {
		t.Fatalf("non-owner download -> %d, want 404: %v", code, m)
	}

	// The owner still gets a download URL. Mark scenarios only after all
	// assertions pass so the coverage gate cannot count a failed scenario.
	code, m, _ = req(http.MethodGet, "/api/files/"+id+"/download", owner, "")
	if code != http.StatusOK {
		t.Fatalf("owner download -> %d: %v", code, m)
	}
	markPass("F11")
	markPass("F12")
}
