package backend

// ConnectParams — параметры подключения из frontend.
type ConnectParams struct {
	PeerAddr    string   `json:"peerAddr"`              // адрес:порт сервера
	Password    string   `json:"password"`              // пароль подключения
	Hashes      []string `json:"hashes"`                // хеши VK
	DeviceID    string   `json:"deviceId,omitempty"`    // ID устройства
	Workers     int      `json:"workers,omitempty"`     // воркеры (кратно 9)
	CaptchaMode string   `json:"captchaMode,omitempty"` // auto/rjs/wv
	ObfsMode    string   `json:"obfsMode,omitempty"`    // audio/video
	Fingerprint string   `json:"fingerprint,omitempty"` // chrome/android/ios/safari/firefox
	TurnTCP     bool     `json:"turnTcp,omitempty"`     // использовать TCP транспорт
	VKAuthMode  string   `json:"vkAuthMode,omitempty"`  // vkcalls / vkworkspace / legacy
}

// ProfileData — данные сервера, хранятся в ~/.config/pwdtt/servers/<name>.json.
type ProfileData struct {
	PeerAddr string   `json:"peer"`              // адрес:порт VPS сервера
	Password string   `json:"password"`          // пароль подключения
	Hashes   []string `json:"hashes"`            // хеши VK-звонков
	Workers  int      `json:"workers,omitempty"` // воркеры (кратно 9)
	Listen   string   `json:"listen"`            // локальный адрес (по умолчанию 127.0.0.1:9000)
	TurnHost string   `json:"turn"`              // переопределение IP TURN
	TurnPort string   `json:"port"`              // переопределение порта TURN
	DeviceID string   `json:"device_id"`         // уникальный ID устройства
	TurnTCP  bool     `json:"turn_tcp"`          // использовать TCP транспорт
}

// AppSettings — настройки приложения, хранятся в ~/.config/pwdtt/config.json.
type AppSettings struct {
	AutoStart      bool     `json:"autoStart"`                // автозапуск при старте системы
	ObfsMode       string   `json:"obfsMode"`                 // audio/video
	ObfsAccepted   bool     `json:"obfsAccepted"`             // пользователь принял предупреждение об обфускации
	TurnTCP        bool     `json:"turnTcp"`                  // использовать TCP транспорт
	CustomExcludes []string `json:"customExcludes,omitempty"` // пользовательские CIDR для прямого доступа мимо туннеля
	DNS            []string `json:"dns,omitempty"`            // DNS серверы (по умолчанию 77.88.8.8, 1.1.1.1)
	AutoReconnect  bool     `json:"autoReconnect"`            // автопереподключение при сбоях воркеров
	BlockIPv6      bool     `json:"blockIPv6"`                // блокировка утечек IPv6
	TunnelMode     string   `json:"tunnelMode,omitempty"`     // "tun" (по умолчанию) или "proxy" (SOCKS5)
	ProxyPort      int      `json:"proxyPort,omitempty"`      // порт SOCKS5 прокси (по умолчанию 10808)
	BypassRuSites  bool     `json:"bypassRuSites,omitempty"`  // прямой доступ к сайтам РФ/Белого списка по чистому IP
	RoutingMode    string   `json:"routingMode,omitempty"`    // "rule" (по правилам) или "global" (все в VPN)
	DirectDomains  []string `json:"directDomains,omitempty"`  // домены для прямого доступа мимо VPN (*.ru, yandex.ru и т.д.)
	DirectRuSuffix bool     `json:"directRuSuffix"`           // автоматически пускать *.ru, *.рф, *.su напрямую
	VKToken        string   `json:"vkToken,omitempty"`        // сохранённый токен VK для автогенерации звонков и авторизации
	VKCookie       string   `json:"vkCookie,omitempty"`       // сохранённые cookie веб-сессии VK (remixsid=...)
	VKUserID       int64    `json:"vkUserId,omitempty"`       // ID пользователя VK
	VKUserName     string   `json:"vkUserName,omitempty"`     // имя пользователя VK
	VKClientID     string   `json:"vkClientId,omitempty"`     // ID приложения VK (по умолчанию 7799655 — VK Звонки)
	VKAutoAPI      bool     `json:"vkAutoApi,omitempty"`      // создание звонков через api.vk.ru -> calls.okcdn.ru и автогенерация при пустых хэшах
	VKAuthMode     string   `json:"vkAuthMode,omitempty"`     // режим авторизации VK: vkcalls / vkworkspace / legacy
	MTU                  int      `json:"mtu,omitempty"`                  // MTU туннеля (по умолчанию 1280)
	WorkersPerHash       int      `json:"workersPerHash,omitempty"`       // воркеров на один хэш (по умолчанию 9)
	BlacklistTTL         int      `json:"blacklistTtl,omitempty"`         // длительность бана сбойного узла в сек (по умолчанию 60)
	KeepaliveInterval    int      `json:"keepaliveInterval,omitempty"`    // интервал keepalive в сек (по умолчанию 15)
	HandshakeConcurrency int      `json:"handshakeConcurrency,omitempty"` // одновременных рукопожатий DTLS (по умолчанию 3)
	AutoAdapterReconnect bool     `json:"autoAdapterReconnect"`           // авто-переподключение при смене адаптера (Wi-Fi/USB)
}
