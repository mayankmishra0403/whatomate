package handlers

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/shridarpatil/whatomate/internal/models"
)

// maxChatImageBytes is WhatsApp's limit for image messages.
const maxChatImageBytes = 5 * 1024 * 1024

// maxChatImageCaption is WhatsApp's limit for an image caption.
const maxChatImageCaption = 1024

// resolveChatMediaFile turns a chatbot node's "image_file" setting (a path
// relative to the media storage directory, e.g. "images/welcome.jpg") into an
// absolute path. It applies the same traversal and symlink checks as
// ServeMedia, so a flow can only reference files inside the storage directory.
func (a *App) resolveChatMediaFile(rel string) (fullPath, cleanRel string, err error) {
	cleanRel = filepath.Clean(strings.TrimSpace(rel))
	if cleanRel == "." || filepath.IsAbs(cleanRel) {
		return "", "", errors.New("image_file must be a path relative to the media storage directory")
	}
	baseDir, err := filepath.Abs(a.getMediaStoragePath())
	if err != nil {
		return "", "", fmt.Errorf("storage path: %w", err)
	}
	fullPath, err = filepath.Abs(filepath.Join(baseDir, cleanRel))
	if err != nil || !strings.HasPrefix(fullPath, baseDir+string(os.PathSeparator)) {
		return "", "", errors.New("image_file is outside the media storage directory")
	}
	info, err := os.Lstat(fullPath)
	if err != nil {
		return "", "", fmt.Errorf("image_file: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", "", errors.New("image_file must be a regular file")
	}
	if info.Size() > maxChatImageBytes {
		return "", "", fmt.Errorf("image_file is %d bytes, WhatsApp allows at most %d", info.Size(), maxChatImageBytes)
	}
	return fullPath, cleanRel, nil
}

// chatImageMimeType returns the MIME type for the image formats WhatsApp
// accepts in image messages.
func chatImageMimeType(path string) (string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg", nil
	case ".png":
		return "image/png", nil
	}
	return "", errors.New("image_file must be a .jpg, .jpeg or .png file")
}

// sendAndSaveChatImage sends an image from the media storage directory with
// the node text as its caption. A text longer than WhatsApp's caption limit is
// sent as a separate text message after the image.
func (a *App) sendAndSaveChatImage(account *models.WhatsAppAccount, contact *models.Contact, rel, text string) error {
	fullPath, cleanRel, err := a.resolveChatMediaFile(rel)
	if err != nil {
		return err
	}
	mimeType, err := chatImageMimeType(cleanRel)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return fmt.Errorf("read image_file: %w", err)
	}

	caption, rest := text, ""
	if utf8.RuneCountInString(text) > maxChatImageCaption {
		caption, rest = "", text
	}

	if _, err := a.SendOutgoingMessage(context.Background(), OutgoingMessageRequest{
		Account:       account,
		Contact:       contact,
		Type:          models.MessageTypeImage,
		MediaData:     data,
		MediaMimeType: mimeType,
		MediaFilename: filepath.Base(cleanRel),
		MediaURL:      cleanRel,
		Caption:       caption,
	}, ChatbotSendOptions()); err != nil {
		return err
	}
	if rest != "" {
		return a.sendAndSaveTextMessage(account, contact, rest)
	}
	return nil
}
