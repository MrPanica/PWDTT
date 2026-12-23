package backend

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"time"

	core "wg-turn-client"
)

// Bridge — мост между App.go и ядром.
type Bridge struct {
	ctx              context.Context
	store            *Store
	onEvent          func(name string, args ...any)
	mu               sync.Mutex
	core             *core.Core
	running          bool
	logFile          *LogFile // полный лог сессии
	session          uint64   // номер сессии; stale forwardEvents не должен трогать новую
	userDisconnected bool     // флаг ручного отключения пользователем
	lastParams       ConnectParams
}

func NewBridge(ctx context.Context, store *Store, onEvent func(string, ...any)) *Bridge {
	return &Bridge{ctx: ctx, store: store, onEvent: onEvent}
}

// Connect подключается к серверу.
func (b *Bridge) Connect(params ConnectParams) error {
	b.mu.Lock()
	if b.running {
		b.mu.Unlock()
		log.Printf("[BRIDGE] Connect rejected: already running")
		return fmt.Errorf("already running")
	}
	// Сразу помечаем как running чтобы заблокировать параллельные вызовы
	b.running = true
	b.session++
	sessID := b.session
	b.userDisconnected = false
	b.lastParams = params
	b.mu.Unlock()

	// resetRunning сбрасывает флаг при любой ошибке до запуска forwardEvents
	resetRunning := func() {
		b.mu.Lock()
		b.running = false
		b.mu.Unlock()
	}

	settings := b.store.LoadSettings()
	authMode := strings.TrimSpace(params.VKAuthMode)
	if authMode == "" {
		authMode = strings.TrimSpace(settings.VKAuthMode)
	}
	if authMode == "" {
		authMode = "vkcalls"
	}

	hashes := params.Hashes
	if len(hashes) == 0 && authMode != "vkworkspace" {
		resetRunning()
		return fmt.Errorf("нет хешей VK")
	}

	workers := params.Workers
	if workers <= 0 {
		wph := settings.WorkersPerHash
		if wph <= 0 {
			wph = 9
		}
		hashCount := len(hashes)
		if hashCount == 0 {
			hashCount = 2
		}
		workers = hashCount * wph
	}

	deviceID := params.DeviceID
	if deviceID == "" {
		deviceID = "unknown"
	}

	cfg := core.Config{
		PeerAddr:             params.PeerAddr,
		Password:             params.Password,
		Hashes:               hashes,
		DeviceID:             deviceID,
		Workers:              workers,
		CaptchaMode:          params.CaptchaMode,
		ObfsMode:             params.ObfsMode,
		Fingerprint:          params.Fingerprint,
		TurnTCP:              params.TurnTCP,
		MTU:                  settings.MTU,
		WorkersPerHash:       settings.WorkersPerHash,
		BlacklistTTL:         settings.BlacklistTTL,
		KeepaliveInterval:    settings.KeepaliveInterval,
		HandshakeConcurrency: settings.HandshakeConcurrency,
		VKToken:              settings.VKToken,
		VKCookie:             settings.VKCookie,
		VKAuthMode:           authMode,
	}

	c := core.New(cfg)
	
	b.mu.Lock()
	b.core = c
	b.logFile = b.store.OpenLogFile()
	b.mu.Unlock()

	events, err := c.Start()
	if err != nil {
		log.Printf("[BRIDGE] core start failed: %v", err)
		c.Stop() // на всякий случай гасим контекст ядра
		b.mu.Lock()
		b.core = nil
		if b.logFile != nil {
			b.logFile.Close()
			b.logFile = nil
		}
		b.running = false
		b.mu.Unlock()
		return fmt.Errorf("core start: %w", err)
	}

	go b.forwardEvents(events, sessID)
	go b.watchNetworkAdapter(b.ctx, sessID)
	return nil
}

func (b *Bridge) Disconnect() {
	b.mu.Lock()
	b.userDisconnected = true
	c := b.core
	b.mu.Unlock()

	// Tear down WireGuard interface immediately — don't wait for core shutdown
	wg.Teardown()
	log.Printf("[BRIDGE] WG интерфейс снят по запросу пользователя")

	if c != nil {
		c.Stop()
	}
}

func (b *Bridge) IsRunning() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running
}

func (b *Bridge) SendCaptchaResult(token string) {
	b.mu.Lock()
	c := b.core
	b.mu.Unlock()
	if c != nil {
		c.SolveCaptcha(token)
	}
}

// forwardEvents читает канал событий ядра и пробрасывает в Wails.
// sessID — поколение сессии, на которую запущен этот горутин: если к моменту
// его завершения уже начата новая сессия (быстрый Disconnect → Connect),
// устаревший горутин не имеет права трогать состояние Bridge.
func (b *Bridge) forwardEvents(events <-chan core.Event, sessID uint64) {
	for ev := range events {
		b.mu.Lock()
		stale := b.session != sessID
		b.mu.Unlock()
		if stale {
			continue // только осушаем канал, без побочных эффектов
		}

		switch ev.Type {
		case core.EventState:
			b.onEvent("state_changed", ev.Status)

		case core.EventLog:
			// Пишем ВСЁ в файл (включая отфильтрованное для UI)
			b.mu.Lock()
			if b.logFile != nil {
				b.logFile.Write(ev.Level, ev.Message)
			}
			b.mu.Unlock()
			// В UI — только отфильтрованное
			if ev.Level != "SKIP" {
				b.onEvent("log", ev.Level, ev.Message)
			}

		case core.EventStats:
			b.onEvent("stats", map[string]any{
				"active":     ev.Active,
				"bytes_up":   ev.BytesUp,
				"bytes_down": ev.BytesDown,
			})

		case core.EventError:
			b.onEvent("error", ev.Message)

		case core.EventEvent:
			switch ev.Name {
			case "wg_config":
				b.onEvent("log", "INFO", "[WG] Применение конфига...")
				wgLogf := func(msg string) {
					b.onEvent("log", "INFO", "[WG] "+msg)
					b.mu.Lock()
					if b.logFile != nil {
						b.logFile.Write("INFO", "[WG] "+msg)
					}
					b.mu.Unlock()
				}
				settings := b.store.LoadSettings()
				opts := WGOptions{
					CustomExcludes: settings.CustomExcludes,
					DNSServers:     settings.DNS,
					BlockIPv6:      settings.BlockIPv6,
					TunnelMode:     settings.TunnelMode,
					ProxyPort:      settings.ProxyPort,
					BypassRuSites:  settings.BypassRuSites,
					RoutingMode:    settings.RoutingMode,
					DirectDomains:  settings.DirectDomains,
					DirectRuSuffix: settings.DirectRuSuffix,
				}
				if err := wg.Apply(ev.Data, ev.TurnIPs, opts, wgLogf); err != nil {
					b.onEvent("error", fmt.Sprintf("[WG] Ошибка: %v", err))
				} else {
					b.onEvent("log", "INFO", "[WG] Конфиг применён, туннель активен")
					b.onEvent("state_changed", "connected")
				}
			case "turn_ips":
				if len(ev.TurnIPs) > 0 {
					AddExcludeRoutes(ev.TurnIPs)
				}
			case "captcha_required":
				b.onEvent("captcha_required", ev.Data)
			case "ready":
				b.onEvent("log", "INFO", "[ЯДРО] Туннель готов к работе")
			default:
				b.onEvent("event", ev.Name)
			}
		}
	}

	b.mu.Lock()
	current := b.session == sessID
	curSession := b.session
	userDisc := b.userDisconnected
	lastParams := b.lastParams
	if current {
		b.running = false
		b.core = nil
		if b.logFile != nil {
			b.logFile.Close()
			b.logFile = nil
		}
	}
	b.mu.Unlock()

	if !current {
		log.Printf("[BRIDGE] Завершение устаревшей сессии проигнорировано (актуальна #%d)", curSession)
		return
	}

	b.onEvent("state_changed", "disconnected")
	log.Printf("[BRIDGE] Ядро завершилось")

	// Авто-переподключение при неожиданном разрыве связи
	settings := b.store.LoadSettings()
	authMode := lastParams.VKAuthMode
	if authMode == "" {
		authMode = settings.VKAuthMode
	}
	if settings.AutoReconnect && !userDisc && (len(lastParams.Hashes) > 0 || authMode == "vkworkspace") {
		b.onEvent("log", "WARN", "[AutoReconnect] Связь разорвана. Повторное подключение через 3 секунды...")
		b.onEvent("state_changed", "connecting")
		go func() {
			time.Sleep(3 * time.Second)
			b.mu.Lock()
			shouldReconnect := !b.userDisconnected && !b.running
			b.mu.Unlock()
			if shouldReconnect {
				log.Printf("[BRIDGE] Попытка авто-переподключения...")
				if err := b.Connect(lastParams); err != nil {
					log.Printf("[BRIDGE] Авто-переподключение не удалось: %v", err)
					b.onEvent("error", fmt.Sprintf("Авто-реконнект: %v", err))
					b.onEvent("state_changed", "disconnected")
				}
			}
		}()
	}
}

// watchNetworkAdapter непрерывно отслеживает физический сетевой шлюз.
// При смене адаптера (например, отключение раздачи по USB и переход на Wi-Fi)
// мягко останавливает сессию, запуская автоматический реконнект через новый интерфейс.
func (b *Bridge) watchNetworkAdapter(ctx context.Context, sessID uint64) {
	if runtime.GOOS != "windows" {
		return
	}

	// Проверяем настройку автопереподключения
	settings := b.store.LoadSettings()
	if !settings.AutoAdapterReconnect {
		return
	}

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	// Даём туннелю и маршрутам 5 секунд на стабилизацию перед мониторингом
	select {
	case <-ctx.Done():
		return
	case <-time.After(5 * time.Second):
	}

	gwMismatchCount := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			b.mu.Lock()
			running := b.running && b.session == sessID && !b.userDisconnected
			b.mu.Unlock()
			if !running {
				return
			}

			// Если настройку отключили на лету
			if !b.store.LoadSettings().AutoAdapterReconnect {
				return
			}

			gw, _ := defaultGatewayWindows()
			if gw == "" {
				// Временный обрыв сети (адаптер отключается). Ждём появления нового.
				gwMismatchCount = 0
				continue
			}

			w := wg
			w.stateMu.Lock()
			physGW := w.physGW
			w.stateMu.Unlock()

			// Если физический шлюз сменился (например, 10.123.x.x -> 192.168.x.x при переходе с USB-модема на Wi-Fi):
			// требуем 2 подтверждения подряд (4с), чтобы не рвать сессию из-за кратковременного флапа при наличии 2 адаптеров.
			if physGW != "" && gw != physGW {
				gwMismatchCount++
				if gwMismatchCount < 2 {
					continue
				}
				log.Printf("[СЕТЬ] Обнаружена смена сетевого адаптера/шлюза (%s -> %s). Автоматическое переподключение...", physGW, gw)
				b.onEvent("log", "WARN", fmt.Sprintf("[СЕТЬ] Смена адаптера (%s -> %s). Переподключение...", physGW, gw))

				b.mu.Lock()
				c := b.core
				b.mu.Unlock()
				if c != nil {
					c.Stop()
				}
				return
			}
			gwMismatchCount = 0
		}
	}
}
