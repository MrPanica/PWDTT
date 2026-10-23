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
}

export type TunnelState = 'idle' | 'connecting' | 'connected' | 'disconnecting';

export const DEFAULT_SETTINGS: AppSettings = {
  autoStart: true,
  obfsMode: 'audio',
  obfsAccepted: false,
  turnTcp: false,
  customExcludes: ['198.51.100.0/24'],
  dns: ['77.88.8.8', '1.1.1.1'],
  autoReconnect: true,
  blockIPv6: true,
  tunnelMode: 'tun',
  proxyPort: 10808,
  bypassRuSites: true,
};
