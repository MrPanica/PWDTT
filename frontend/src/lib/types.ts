export interface Server {
  id: string;
  name: string;
  host: string;
  password: string;
  deviceId?: string;
  ping?: number;
  icon?: string;
  hashes?: [string, string, string, string];
  power?: number;
}

export interface AppSettings {
  autoStart: boolean;
  obfsMode: 'audio' | 'video';
  obfsAccepted: boolean;
  turnTcp: boolean;
  customExcludes?: string[];
  dns?: string[];
  autoReconnect?: boolean;
  blockIPv6?: boolean;
  tunnelMode?: 'tun' | 'proxy';
  proxyPort?: number;
  bypassRuSites?: boolean;
  routingMode?: 'rule' | 'global';
  directDomains?: string[];
  directRuSuffix?: boolean;
  vkToken?: string;
  vkCookie?: string;
  vkUserId?: number;
  vkUserName?: string;
  vkClientId?: string;
  vkAutoApi?: boolean;
  vkAuthMode?: 'vkcalls' | 'vkworkspace' | 'legacy';
  mtu?: number;
  workersPerHash?: number;
  blacklistTtl?: number;
  keepaliveInterval?: number;
  handshakeConcurrency?: number;
  autoAdapterReconnect?: boolean;
}

export interface VKProfileInfo {
  authorized: boolean;
  userId?: number;
  userName?: string;
  token?: string;
}

export interface ConnectionInfo {
  pid: number;
  process: string;
  protocol: string;
  localAddr: string;
  remoteAddr: string;
  remoteHost?: string;
  state: string;
  route: string;
  routeReason: string;
}

export interface TrafficStats {
  downloadSpeed: number;
  uploadSpeed: number;
  totalRx: number;
  totalTx: number;
  tunnelActive: boolean;
  totalConns: number;
  tunnelConns: number;
  directConns: number;
  localConns: number;
}

export interface ConnectionsSnapshot {
  stats: TrafficStats;
  connections: ConnectionInfo[];
}

export type TunnelState = 'idle' | 'connecting' | 'connected' | 'disconnecting';

export const DEFAULT_SETTINGS: AppSettings = {
  autoStart: true,
  obfsMode: 'audio',
  obfsAccepted: false,
  turnTcp: false,
  customExcludes: [],
  dns: ['1.1.1.1', '8.8.8.8'],
  autoReconnect: true,
  blockIPv6: true,
  tunnelMode: 'tun',
  proxyPort: 10808,
  bypassRuSites: true,
  routingMode: 'rule',
  directRuSuffix: true,
  directDomains: [
    'yandex.ru', '*.yandex.ru', 'ya.ru',
    'yandex.com', '*.yandex.com', 'yandex.net', '*.yandex.net', 'yastatic.net', '*.yastatic.net',
    'vk.com', '*.vk.com', 'vk.ru', '*.vk.ru', 'vk.cc', '*.vk.cc',
    'userapi.com', '*.userapi.com', 'vk-cdn.net', '*.vk-cdn.net', 'vkuservideo.net', 'vkuseraudio.net',
    'mail.ru', '*.mail.ru', 'ok.ru', '*.ok.ru', 'mycdn.me', '*.mycdn.me', 'vmailru.net', '*.vmailru.net',
    'gosuslugi.ru', '*.gosuslugi.ru',
    'sberbank.ru', 'sberbank.com', 'sber.ru', 'tbank.ru', 'tinkoff.ru', 'tinkoff.com', 'alfabank.ru', 'vtb.ru',
    'ozon.ru', '*.ozon.ru', 'ozone.ru', '*.ozone.ru', 'ozonusercontent.com',
    'wildberries.ru', '*.wildberries.ru', 'wb.ru', '*.wb.ru', 'wbstatic.net', 'avito.ru', 'avito.st',
    'rutube.ru', '*.rutube.ru', 'rutube.tv', 'kinopoisk.ru', '2gis.ru', '2gis.com', 'hh.ru', 'hh.kz', 'selectel.ru', 'selectel.org',
    'kaspersky.com', '*.kaspersky.com', 'drweb.com', 'habr.com', 'pikabu.org', 'gismeteo.com', 'litres.com', 'ivi.tv', 'timeweb.com', 'stepik.org'
  ],
  vkClientId: '7799655',
  vkAuthMode: 'vkcalls',
  mtu: 1280,
  workersPerHash: 9,
  blacklistTtl: 60,
  keepaliveInterval: 15,
  handshakeConcurrency: 3,
  autoAdapterReconnect: true,
};
