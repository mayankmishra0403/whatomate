package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/shridarpatil/whatomate/internal/config"
	"github.com/shridarpatil/whatomate/internal/models"
	"github.com/shridarpatil/whatomate/pkg/whatsapp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveChatMediaFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "images"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "images", "welcome.jpg"), []byte("jpg"), 0o644))
	outside := filepath.Join(t.TempDir(), "secret.jpg")
	require.NoError(t, os.WriteFile(outside, []byte("nope"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "images", "link.jpg")))
	big := filepath.Join(dir, "images", "big.jpg")
	require.NoError(t, os.WriteFile(big, make([]byte, maxChatImageBytes+1), 0o644))

	a := &App{Config: &config.Config{Storage: config.StorageConfig{LocalPath: dir}}}

	full, rel, err := a.resolveChatMediaFile(" images/welcome.jpg ")
	require.NoError(t, err)
	assert.Equal(t, "images/welcome.jpg", rel)
	assert.Equal(t, filepath.Join(dir, "images", "welcome.jpg"), full)

	for name, in := range map[string]string{
		"traversal": "../" + filepath.Base(filepath.Dir(outside)) + "/secret.jpg",
		"absolute":  outside,
		"empty":     "",
		"symlink":   "images/link.jpg",
		"missing":   "images/none.jpg",
		"directory": "images",
		"too big":   "images/big.jpg",
	} {
		_, _, err := a.resolveChatMediaFile(in)
		assert.Error(t, err, name)
	}
}

func TestChatImageMimeType(t *testing.T) {
	for in, want := range map[string]string{"a.jpg": "image/jpeg", "a.JPEG": "image/jpeg", "a.png": "image/png"} {
		got, err := chatImageMimeType(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{"a.gif", "a.webp", "a"} {
		_, err := chatImageMimeType(in)
		assert.Error(t, err, in)
	}
}

// newImageGraphTestApp is newGraphTestFixtures with a mock WhatsApp server
// that answers media uploads with an id and records every message payload.
func newImageGraphTestApp(t *testing.T) (*App, *models.WhatsAppAccount, *models.Contact, *models.ChatbotSession, *[]map[string]any, string) {
	t.Helper()
	app, org, account, contact, session := newGraphTestFixtures(t)
	_ = org
	var mu sync.Mutex
	sent := []map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/media") {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "media-123"})
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		sent = append(sent, body)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"messages": []map[string]string{{"id": "wamid.mock"}}})
	}))
	t.Cleanup(srv.Close)
	app.WhatsApp = whatsapp.NewWithBaseURL(app.Log, srv.URL)
	dir := t.TempDir()
	app.Config = &config.Config{Storage: config.StorageConfig{LocalPath: dir}}
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "images"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "images", "welcome.jpg"), []byte("\xff\xd8\xffjpg"), 0o644))
	return app, account, contact, session, &sent, dir
}

func imageFlow(t *testing.T, app *App, account *models.WhatsAppAccount, imageFile string) *models.ChatbotFlow {
	t.Helper()
	flow := &models.ChatbotFlow{
		BaseModel:       models.BaseModel{ID: uuid.New()},
		OrganizationID:  account.OrganizationID,
		WhatsAppAccount: account.Name,
		Name:            "image welcome",
		IsEnabled:       true,
		Graph: models.JSONB{
			"version": 2, "entry_node": "m1",
			"nodes": []any{map[string]any{"id": "m1", "type": "message", "label": "welcome",
				"config": map[string]any{"message": "Hare Krishna{{if contact_name}}, {{contact_name}}{{endif}}!", "image_file": imageFile}}},
			"edges": []any{},
		},
	}
	require.NoError(t, app.DB.Create(flow).Error)
	return flow
}

func TestRunChatGraph_MessageImageSentWithCaption(t *testing.T) {
	app, account, contact, session, sent, _ := newImageGraphTestApp(t)
	flow := imageFlow(t, app, account, "images/welcome.jpg")

	require.NoError(t, app.runChatGraph(account, contact, session, flow, "hi", "", nil))

	require.Len(t, *sent, 1)
	msg := (*sent)[0]
	assert.Equal(t, "image", msg["type"])
	img, _ := msg["image"].(map[string]any)
	assert.Equal(t, "media-123", img["id"])
	assert.Contains(t, img["caption"], "Hare Krishna")

	var saved models.Message
	require.NoError(t, app.DB.Where("contact_id = ?", contact.ID).Order("created_at desc").First(&saved).Error)
	assert.Equal(t, models.MessageTypeImage, saved.MessageType)
	assert.Equal(t, "images/welcome.jpg", saved.MediaURL)
}

func TestRunChatGraph_MessageImageMissingFallsBackToText(t *testing.T) {
	app, account, contact, session, sent, _ := newImageGraphTestApp(t)
	flow := imageFlow(t, app, account, "images/missing.jpg")

	require.NoError(t, app.runChatGraph(account, contact, session, flow, "hi", "", nil))

	require.Len(t, *sent, 1)
	assert.Equal(t, "text", (*sent)[0]["type"])
	require.NoError(t, app.DB.First(session, session.ID).Error)
	assert.Equal(t, models.SessionStatusCompleted, session.Status)
}
