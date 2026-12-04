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
    'vk.com', '*.vk.com', 'vk.ru', '*.vk.ru',
    'mail.ru', '*.mail.ru', 'ok.ru', '*.ok.ru',
    'gosuslugi.ru', '*.gosuslugi.ru',
    'sberbank.ru', 'sber.ru', 'tbank.ru', 'tinkoff.ru', 'alfabank.ru', 'vtb.ru',
    'ozon.ru', '*.ozon.ru', 'wildberries.ru', '*.wildberries.ru', 'avito.ru',
    'rutube.ru', '*.rutube.ru', 'kinopoisk.ru', '2gis.ru', 'hh.ru', 'selectel.ru'
  ],
  vkClientId: '7799655',
  mtu: 1280,
  workersPerHash: 9,
  blacklistTtl: 60,
  keepaliveInterval: 15,
  handshakeConcurrency: 3,
  autoAdapterReconnect: true,
};
