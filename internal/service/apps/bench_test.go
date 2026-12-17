package apps

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/store"
)

type benchProvider struct {
	apps []InstalledApp
	png  []byte
}

func (p benchProvider) ListInstalled() ([]InstalledApp, error) { return p.apps, nil }
func (p benchProvider) IconPNG(path string, size int) ([]byte, error) {
	return p.png, nil
}
func (p benchProvider) Launch(app InstalledApp) error { return nil }

func makeBenchPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: 50, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func BenchmarkAppsSearch200(b *testing.B) {
	st, err := store.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	m, err := media.Start()
	if err != nil {
		b.Fatal(err)
	}
	defer m.Close(context.Background())

	list := make([]InstalledApp, 0, 200)
	for i := range 200 {
		name := fmt.Sprintf("应用工具_%03d", i)
		if i == 150 {
			name = "网易云音乐"
		}
		list = append(list, InstalledApp{
			Name: name,
			ID:   fmt.Sprintf("com.example.app%03d", i),
			Path: fmt.Sprintf("/Applications/AppTool_%03d.app", i),
		})
	}
	svc, err := New(st, m, benchProvider{apps: list, png: makeBenchPNG()})
	if err != nil {
		b.Fatal(err)
	}
	_, _ = svc.Refresh()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		items, err := svc.Search("wyyyy", 40)
		if err != nil || len(items) == 0 {
			b.Fatalf("expected hit, err=%v", err)
		}
	}
}
