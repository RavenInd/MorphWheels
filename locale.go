package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
)

// Translate only embedded UI literals, before the renderer receives pack data.
// Never interpolate device, file, wheel, clip, or user strings into the source.
var uiLiteral = regexp.MustCompile(`[А-ЯЁа-яё](?:[А-ЯЁа-яёA-Za-z0-9 ,.?!:;%·—–…()«»→ /+_‑-]*[А-ЯЁа-яёA-Za-z0-9…!?».)%])?`)
var catalog = sync.OnceValue(func() map[string]string {
	b, _ := ui.ReadFile("web/en.json")
	var c map[string]string
	if json.Unmarshal(b, &c) != nil {
		return nil
	}
	return c
})
var englishAssets = sync.OnceValue(func() map[string][]byte {
	assets := map[string][]byte{}
	for _, name := range []string{"/index.html", "/app.js", "/bindings.js", "/integration.js"} {
		raw, _ := ui.ReadFile("web" + name)
		txt := uiLiteral.ReplaceAllStringFunc(string(raw), func(k string) string {
			if v := catalog()[k]; v != "" {
				return v
			}
			return k
		})
		if name == "/index.html" {
			txt = strings.Replace(txt, `<html lang="ru">`, `<html lang="en">`, 1)
			txt = strings.Replace(txt, `lang="en">English</button>`, `lang="ru">Русский</button>`, 1)
		}
		assets[name] = []byte(txt)
	}
	return assets
})

func (s *Studio) english() bool {
	v := s.current.Load()
	return v != nil && v.lib.Options.Language == "en"
}

func englishStatus(v string) string {
	if msg, trace, ok := strings.Cut(v, " · Route "); ok && strings.HasPrefix(msg, "Ошибка звука · MW12 · ") {
		if text := catalog()[msg]; text != "" {
			return text + " · Route " + trace
		}
	}
	if text := catalog()[v]; text != "" {
		return text
	}
	for _, p := range []string{"Авто-PTT · ", "Чат · ", "PTT команды · ", "Скопировано · ", "Ошибка звука · ", "Запрошено нажатие PTT · ", "Отправлен ввод · ", "Проверка звука · ", "Звук · "} {
		if rest, ok := strings.CutPrefix(v, p); ok {
			return catalog()[p] + rest
		}
	}
	return v
}

func (s *Studio) localResponse(path string, data any, e error) (any, error) {
	if !s.english() {
		return data, e
	}
	if e != nil {
		return nil, errors.New(englishStatus(e.Error()))
	}
	switch v := data.(type) {
	case directInfo:
		v.Detail = englishStatus(v.Detail)
		if i := strings.Index(v.Name, " · "); i >= 0 {
			for _, suffix := range []string{"Настройки Dota", "Системный вход связи · предположение", "Выбран вручную", "Активный вход Dota"} {
				if pre, ok := strings.CutSuffix(v.Name, " · "+suffix); ok {
					v.Name = pre + " · " + englishStatus(suffix)
					break
				}
			}
		}
		return v, nil
	case string:
		if path == "/steam-mode" || path == "/steam-setup" || path == "/steam-detach" || path == "/dota-restore" || path == "/play" {
			return englishStatus(v), nil
		}
	}
	return data, nil
}
