package backend

import (
	"context"
	"fmt"
	"strings"
	"time"

	core "wg-turn-client"

	wails "github.com/wailsapp/wails/v2/pkg/runtime"
)

const Version = "1.8.0"

// App — главный объект приложения.
// Wails привязывает его методы к frontend через Bind().
type App struct {
	ctx    context.Context
	bridge *Bridge
	store  *Store
}

// NewApp создаёт App. Вызывается из main() до wails.Run().
func NewApp() *App {
	return &App{
		store: NewStore(),
	}
}

// ═══════════════════════════════════════════════════
// WAILS LIFECYCLE
// ═══════════════════════════════════════════════════

// Startup вызывается Wails после создания webview.
func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx

	settings := a.store.LoadSettings()
	a.bridge = NewBridge(ctx, a.store, a.onBridgeEvent)

	if settings.AutoStart {
		a.SetAutoStart(true)
	}

	// Уборка маршрутов, оставшихся от краша прошлого запуска
	go CleanupStaleExcludeRoutes(func(msg string) {
		a.onBridgeEvent("log", "INFO", "[WG] "+msg)
	})
}

// Shutdown вызывается Wails при закрытии приложения.
func (a *App) Shutdown(ctx context.Context) {
	if a.bridge != nil {
		a.bridge.Disconnect()
	}
}

// ═══════════════════════════════════════════════════
// WAILS BINDINGS
// ═══════════════════════════════════════════════════

func (a *App) Connect(params ConnectParams) error {
	settings := a.store.LoadSettings()
	authMode := strings.TrimSpace(params.VKAuthMode)
	if authMode == "" {
		authMode = settings.VKAuthMode
	}
	if len(params.Hashes) == 0 && authMode != "vkworkspace" {
		if settings.VKAutoAPI && settings.VKToken != "" {
			hashes, err := a.GenerateVKCalls(4)
			if err != nil && len(hashes) == 0 {
				return fmt.Errorf("авто-API VK: %w", err)
			}
			params.Hashes = hashes
		}
	}
	return a.bridge.Connect(params)
}

func (a *App) Disconnect() {
	a.bridge.Disconnect()
}

func (a *App) IsRunning() bool {
	return a.bridge.IsRunning()
}

func (a *App) GetVersion() string {
	return Version
}

// ═══════════════════════════════════════════════════
// PROFILES
// ═══════════════════════════════════════════════════

func (a *App) GetProfile(name string) (*ProfileData, error) {
	return a.store.LoadProfile(name)
}

func (a *App) SaveProfile(name string, p ProfileData) error {
	return a.store.SaveProfile(name, p)
}

func (a *App) DeleteProfile(name string) error {
	return a.store.DeleteProfile(name)
}

func (a *App) ListProfiles() map[string]ProfileData {
	return a.store.ListProfiles()
}

// ═══════════════════════════════════════════════════
// SETTINGS
// ═══════════════════════════════════════════════════

func (a *App) GetAutoStart() bool {
	return a.store.LoadSettings().AutoStart
}

func (a *App) SetAutoStart(v bool) error {
	settings := a.store.LoadSettings()
	settings.AutoStart = v
	a.store.SaveSettings(settings)
	return setAutoStart(v)
}

func (a *App) GetObfsMode() string {
	return a.store.LoadSettings().ObfsMode
}

func (a *App) SetObfsMode(mode string) error {
	settings := a.store.LoadSettings()
	settings.ObfsMode = mode
	return a.store.SaveSettings(settings)
}

func (a *App) GetObfsAccepted() bool {
	return a.store.LoadSettings().ObfsAccepted
}

func (a *App) SetObfsAccepted(v bool) error {
	settings := a.store.LoadSettings()
	settings.ObfsAccepted = v
	return a.store.SaveSettings(settings)
}

func (a *App) GetSettings() AppSettings {
	return a.store.LoadSettings()
}

func (a *App) SaveSettings(settings AppSettings) error {
	// Сохраняем VK-сессию и токены с диска: общий SaveSettings с фронтенда
	// не должен случайно затирать vkCookie/vkToken (вход/выход идут через LoginVK/LogoutVK).
	existing := a.store.LoadSettings()
	if existing.VKToken != "" {
		settings.VKToken = existing.VKToken
	}
	if existing.VKCookie != "" {
		settings.VKCookie = existing.VKCookie
	}
	if existing.VKUserID != 0 {
		settings.VKUserID = existing.VKUserID
	}
	if existing.VKUserName != "" {
		settings.VKUserName = existing.VKUserName
	}
	if err := a.store.SaveSettings(settings); err != nil {
		return err
	}
	_ = setAutoStart(settings.AutoStart)
	return nil
}

func (a *App) SetTurnTCP(v bool) error {
	settings := a.store.LoadSettings()
	settings.TurnTCP = v
	return a.store.SaveSettings(settings)
}

func (a *App) syncActiveRoutesIfConnected(settings AppSettings) {
	if wg.IsTunnelActive() {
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
		go wg.SyncExcludeRoutes(opts, func(msg string) {
			a.onBridgeEvent("log", "INFO", "[WG] "+msg)
		})
	}
}

func (a *App) SetCustomExcludes(excludes []string) error {
	settings := a.store.LoadSettings()
	settings.CustomExcludes = excludes
	err := a.store.SaveSettings(settings)
	if err == nil {
		a.syncActiveRoutesIfConnected(settings)
	}
	return err
}

func (a *App) SetDNS(dns []string) error {
	settings := a.store.LoadSettings()
	settings.DNS = dns
	return a.store.SaveSettings(settings)
}

func (a *App) SetAutoReconnect(v bool) error {
	settings := a.store.LoadSettings()
	settings.AutoReconnect = v
	return a.store.SaveSettings(settings)
}

func (a *App) SetBlockIPv6(v bool) error {
	settings := a.store.LoadSettings()
	settings.BlockIPv6 = v
	return a.store.SaveSettings(settings)
}

func (a *App) SetTunnelMode(mode string) error {
	settings := a.store.LoadSettings()
	settings.TunnelMode = mode
	return a.store.SaveSettings(settings)
}

func (a *App) SetProxyPort(port int) error {
	settings := a.store.LoadSettings()
	settings.ProxyPort = port
	return a.store.SaveSettings(settings)
}

func (a *App) SetBypassRuSites(v bool) error {
	settings := a.store.LoadSettings()
	settings.BypassRuSites = v
	err := a.store.SaveSettings(settings)
	if err == nil {
		a.syncActiveRoutesIfConnected(settings)
	}
	return err
}

func (a *App) SetRoutingMode(mode string) error {
	settings := a.store.LoadSettings()
	settings.RoutingMode = mode
	err := a.store.SaveSettings(settings)
	if err == nil {
		a.syncActiveRoutesIfConnected(settings)
	}
	return err
}

func (a *App) SetDirectDomains(domains []string) error {
	settings := a.store.LoadSettings()
	settings.DirectDomains = domains
	err := a.store.SaveSettings(settings)
	if err == nil {
		a.syncActiveRoutesIfConnected(settings)
	}
	return err
}

func (a *App) SetDirectRuSuffix(v bool) error {
	settings := a.store.LoadSettings()
	settings.DirectRuSuffix = v
	err := a.store.SaveSettings(settings)
	if err == nil {
		a.syncActiveRoutesIfConnected(settings)
	}
	return err
}

func (a *App) GetDefaultDirectDomains() []string {
	return defaultDirectDomains
}

func (a *App) GetVKAuthURL(clientID string) string {
	if clientID == "" {
		s := a.store.LoadSettings()
		clientID = s.VKClientID
	}
	return GetVKAuthURL(clientID)
}

func (a *App) SetVKClientID(id string) error {
	settings := a.store.LoadSettings()
	settings.VKClientID = strings.TrimSpace(id)
	return a.store.SaveSettings(settings)
}

func (a *App) SetVKAutoAPI(v bool) error {
	settings := a.store.LoadSettings()
	settings.VKAutoAPI = v
	return a.store.SaveSettings(settings)
}

// StartInAppVKAuth открывает встроенное окно авторизации VK (app-mode) и возвращает авторизованный профиль.
func (a *App) StartInAppVKAuth() (*VKProfileInfo, error) {
	settings := a.store.LoadSettings()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	token, cookie, err := InAppVKAuthWithCookies(ctx, settings.VKClientID, a.store.baseDir)
	if err != nil {
		return nil, err
	}

	return a.loginVKWithCreds(token, cookie)
}

func (a *App) LoginVK(tokenOrURL string) (*VKProfileInfo, error) {
	if cookie := ExtractVKCookie(tokenOrURL); cookie != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		webToken, err := ExchangeVKCookieToWebToken(ctx, cookie)
		if err != nil {
			return nil, err
		}
		return a.loginVKWithCreds(webToken, cookie)
	}

	token := ExtractVKToken(tokenOrURL)
	if token == "" {
		return nil, fmt.Errorf("токен или cookie не найдены")
	}
	return a.loginVKWithCreds(token, "")
}

func (a *App) loginVKWithCreds(token string, cookie string) (*VKProfileInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	uid, name, err := FetchVKUserProfile(ctx, token)
	if err != nil {
		return nil, err
	}

	settings := a.store.LoadSettings()
	settings.VKToken = token
	settings.VKCookie = cookie
	settings.VKUserID = uid
	settings.VKUserName = name
	if err := a.store.SaveSettings(settings); err != nil {
		return nil, fmt.Errorf("сохранение настроек: %w", err)
	}

	return &VKProfileInfo{
		Authorized: true,
		UserID:     uid,
		UserName:   name,
		Token:      token,
	}, nil
}

func (a *App) GetVKStatus() *VKProfileInfo {
	settings := a.store.LoadSettings()
	if settings.VKToken == "" && settings.VKCookie == "" {
		return &VKProfileInfo{Authorized: false}
	}
	return &VKProfileInfo{
		Authorized: true,
		UserID:     settings.VKUserID,
		UserName:   settings.VKUserName,
		Token:      settings.VKToken,
	}
}

func (a *App) LogoutVK() error {
	settings := a.store.LoadSettings()
	settings.VKToken = ""
	settings.VKCookie = ""
	settings.VKUserID = 0
	settings.VKUserName = ""
	return a.store.SaveSettings(settings)
}

func (a *App) GenerateVKCalls(count int) ([]string, error) {
	if count <= 0 || count > 8 {
		count = 4
	}
	settings := a.store.LoadSettings()
	if settings.VKToken == "" {
		return nil, fmt.Errorf("сначала выполните вход через ВКонтакте")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var hashes []string
	for i := 0; i < count; i++ {
		var hash string
		var err error
		if settings.VKAutoAPI {
			hash, err = CreateSingleVKCallAutoAPI(ctx, settings.VKToken)
		} else {
			hash, err = CreateSingleVKCall(ctx, settings.VKToken)
		}
		if err != nil {
			return hashes, fmt.Errorf("ошибка создания звонка #%d: %w", i+1, err)
		}
		hashes = append(hashes, hash)
		time.Sleep(300 * time.Millisecond)
	}

	return hashes, nil
}

func (a *App) AutoApplyVKCalls(serverName string) ([]string, error) {
	hashes, err := a.GenerateVKCalls(4)
	if err != nil && len(hashes) == 0 {
		return nil, err
	}
	if serverName != "" {
		prof, err := a.store.LoadProfile(serverName)
		if err == nil && prof != nil {
			prof.Hashes = hashes
			_ = a.store.SaveProfile(serverName, *prof)
		}
	}
	return hashes, nil
}

// CheckVKHashes проверяет список VK-хешей звонков через анонимное API VK Calls.
func (a *App) CheckVKHashes(hashes []string) ([]core.HashCheckResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return core.ValidateVKHashes(ctx, hashes), nil
}

func (a *App) CheckUpdate() *UpdateInfo {
	info, err := CheckUpdate(Version)
	if err != nil {
		return &UpdateInfo{Available: false}
	}
	return info
}

func (a *App) GetConnectionsSnapshot() (*ConnectionsSnapshot, error) {
	tunnelActive := a.IsRunning() && IsTunnelActive()

	excludes := GetActiveExcludeCIDRs()
	settings := a.store.LoadSettings()
	if len(excludes) == 0 {
		excludes = append(excludes, settings.CustomExcludes...)
		if settings.BypassRuSites {
			excludes = append(excludes, ruWhitelistCIDRs...)
		}
	}

	PollWindowsDNSCache()

	conns, err := GetSystemConnections(excludes, tunnelActive)
	if err != nil {
		return nil, err
	}

	rx, tx, _ := GetInterfaceTraffic()
	downSpeed, upSpeed, totalRx, totalTx := globalTrafficTracker.UpdateTraffic(rx, tx)

	var tunnelCount, directCount, localCount int
	for _, c := range conns {
		switch c.Route {
		case "tunnel":
			tunnelCount++
		case "direct":
			directCount++
		case "local":
			localCount++
		}
	}

	stats := TrafficStats{
		DownloadSpeed: downSpeed,
		UploadSpeed:   upSpeed,
		TotalRx:       totalRx,
		TotalTx:       totalTx,
		TunnelActive:  tunnelActive,
		TotalConns:    len(conns),
		TunnelConns:   tunnelCount,
		DirectConns:   directCount,
		LocalConns:    localCount,
	}

	return &ConnectionsSnapshot{
		Stats:       stats,
		Connections: conns,
	}, nil
}

// ═══════════════════════════════════════════════════
// INTERNAL
// ═══════════════════════════════════════════════════

func (a *App) onBridgeEvent(name string, args ...any) {
	wails.EventsEmit(a.ctx, name, args...)
}
