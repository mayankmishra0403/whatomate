package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/shridarpatil/whatomate/internal/crypto"
	"github.com/shridarpatil/whatomate/pkg/whatsapp"
	"github.com/shridarpatil/whatomate/test/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

// GetCallPermission must send the decrypted access token to Meta. Tokens are
// stored encrypted; sending the "enc:..." value gives Meta error 190.
func TestApp_GetCallPermission_SendsDecryptedToken(t *testing.T) {
	const plainToken = "EAAG-plain-test-token"
	const key = "test-encryption-key"

	var mu sync.Mutex
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"permission": map[string]any{"status": "temporary"}})
	}))
	t.Cleanup(srv.Close)

	app := newTestApp(t, withWhatsApp(whatsapp.NewWithBaseURL(testutil.NopLogger(), srv.URL)))
	app.Config.App.EncryptionKey = key

	org := testutil.CreateTestOrganization(t, app.DB)
	role := testutil.CreateTestRoleWithKeys(t, app.DB, org.ID, "calls-r", []string{"outgoing_calls:read"})
	user := testutil.CreateTestUser(t, app.DB, org.ID, testutil.WithRoleID(&role.ID))
	contact := testutil.CreateTestContact(t, app.DB, org.ID)
	account := testutil.CreateTestWhatsAppAccount(t, app.DB, org.ID)

	enc, err := crypto.Encrypt(plainToken, key)
	require.NoError(t, err)
	require.NotEqual(t, plainToken, enc)
	require.NoError(t, app.DB.Model(account).Update("access_token", enc).Error)

	req := testutil.NewGETRequest(t)
	testutil.SetAuthContext(req, org.ID, user.ID)
	testutil.SetPathParam(req, "contactId", contact.ID.String())
	testutil.SetQueryParam(req, "whatsapp_account", account.Name)

	require.NoError(t, app.GetCallPermission(req))
	assert.Equal(t, fasthttp.StatusOK, testutil.GetResponseStatusCode(req), string(testutil.GetResponseBody(req)))

	mu.Lock()
	defer mu.Unlock()
	assert.Contains(t, gotPath, "/call_permissions")
	assert.Equal(t, "Bearer "+plainToken, gotAuth, "Meta must receive the decrypted token")
}
