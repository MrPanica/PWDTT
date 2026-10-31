import { useEffect, useRef, useState } from 'react';
import QRCode from 'qrcode';
import { IconQrcode, IconX, IconCopy, IconCheck } from '@tabler/icons-react';
import { toastStore } from '../lib/stores/toastStore';
import { settingsStore } from '../lib/store';

interface Props {
  name: string;
  host: string;
  password: string;
  hashes: string[];
  power?: number;
  onClose: () => void;
}

export interface ExportQrOptions {
  includeVkToken?: boolean;
  vkToken?: string;
  includeRouting?: boolean;
  routingMode?: 'rule' | 'global';
  bypassRuSites?: boolean;
  directDomains?: string[];
  includeSettings?: boolean;
  dns?: string[];
  mtu?: number;
}

export function buildCsqttUrl(
  host: string,
  password: string,
  hashes: string[],
  power?: number,
  options?: ExportQrOptions,
): string {
  const lastColon = host.lastIndexOf(':');
  const ip = lastColon !== -1 ? host.slice(0, lastColon) : host;
  const port = lastColon !== -1 ? host.slice(lastColon + 1) : '56000';

  const parts: string[] = [
    'v=2',
    `host=${encodeURIComponent(ip)}`,
    `peer=${port}`,
    `password=${encodeURIComponent(password)}`,
  ];

  // 1. VK Token vs Hashes
  if (options?.includeVkToken && options.vkToken?.trim()) {
    parts.push(`token=${encodeURIComponent(options.vkToken.trim())}`);
  } else {
    const cleanHashes = hashes.map(h => h.trim()).filter(Boolean);
    if (cleanHashes.length > 0) {
      parts.push(`hashes=${cleanHashes.join('+')}`);
    }
  }

  // 2. Settings (Workers/Power, DNS, MTU)
  if (options?.includeSettings !== false) {
    const workers = power || 36;
    if (workers > 0) {
      parts.push(`workers=${workers}`);
    }
    if (options?.dns && options.dns.length > 0) {
      parts.push(`dns=${encodeURIComponent(options.dns.join(','))}`);
    }
    if (options?.mtu && options.mtu >= 1280 && options.mtu <= 1500) {
      parts.push(`mtu=${options.mtu}`);
    }
  } else if (power) {
    parts.push(`workers=${power}`);
  }

  // 3. Routing (Rule/Global, bypass RU, compact domains)
  if (options?.includeRouting) {
    const mode = options.routingMode || 'rule';
    parts.push(`routing=${mode}`);
    if (options.bypassRuSites) {
      parts.push('bypass_ru=1');
    }
    if (options.directDomains && options.directDomains.length > 0) {
      const cleanDomains = options.directDomains
        .map(d => d.trim().toLowerCase())
        .filter(Boolean)
        .slice(0, 15);
      if (cleanDomains.length > 0) {
        parts.push(`domains=${encodeURIComponent(cleanDomains.join(','))}`);
      }
    }
  }

  return `csqtt://connect?${parts.join('&')}`;
}

export default function ExportQrModal({ name, host, password, hashes, power, onClose }: Props) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [copied, setCopied] = useState(false);

  const settings = settingsStore.get();
  const hasVkToken = Boolean(settings.vkToken?.trim());

  const [includeVkToken, setIncludeVkToken] = useState(hasVkToken);
  const [includeRouting, setIncludeRouting] = useState(true);
  const [includeSettings, setIncludeSettings] = useState(true);

  const url = buildCsqttUrl(host, password, hashes, power, {
    includeVkToken,
    vkToken: settings.vkToken,
    includeRouting,
    routingMode: settings.routingMode,
    bypassRuSites: settings.bypassRuSites || settings.directRuSuffix,
    directDomains: settings.directDomains,
    includeSettings,
    dns: settings.dns,
    mtu: settings.mtu,
  });

  useEffect(() => {
    if (canvasRef.current) {
      QRCode.toCanvas(canvasRef.current, url, {
        width: 220,
        margin: 2,
        color: {
          dark: '#000000',
          light: '#ffffff',
        },
      }).catch(err => {
        console.error('Failed to generate QR:', err);
      });
    }
  }, [url]);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(url);
      setCopied(true);
      toastStore.show('Ссылка csqtt:// скопирована в буфер', 2500);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      toastStore.show('Не удалось скопировать', 2000);
    }
  };

  return (
    <>
      <style>{`
        .qr-overlay { position: fixed; inset: 0; background: var(--overlay-bg); backdrop-filter: blur(4px); display: flex; align-items: center; justify-content: center; z-index: 110; animation: overlay-in 0.25s ease-out; }
        .qr-modal { background: var(--surface); border-radius: 14px; padding: 22px; width: 380px; max-width: 95vw; box-shadow: var(--shadow); border: 1px solid var(--border); animation: modal-in 0.25s ease-out; display: flex; flex-direction: column; align-items: center; }
        .qr-header { display: flex; align-items: center; justify-content: space-between; width: 100%; margin-bottom: 12px; color: var(--text); }
        .qr-title { font-size: 16px; font-weight: 600; flex: 1; margin-left: 8px; color: var(--text); }
        .qr-close { background: none; border: none; cursor: pointer; color: var(--text-4); padding: 4px; border-radius: 6px; display: flex; align-items: center; }
        .qr-close:hover { color: var(--text); }
        .qr-canvas-wrap { background: #ffffff; padding: 10px; border-radius: 12px; box-shadow: 0 4px 14px rgba(0,0,0,0.12); margin-bottom: 12px; display: flex; align-items: center; justify-content: center; }
        .qr-options { width: 100%; display: flex; flex-direction: column; gap: 8px; margin-bottom: 12px; background: var(--bg); border: 1px solid var(--border); border-radius: 10px; padding: 10px 12px; }
        .qr-option-item { display: flex; align-items: flex-start; gap: 10px; cursor: pointer; user-select: none; }
        .qr-option-item.disabled { opacity: 0.55; cursor: not-allowed; }
        .qr-option-item input[type="checkbox"] { margin-top: 2px; width: 16px; height: 16px; cursor: pointer; accent-color: var(--accent); }
        .qr-option-text { display: flex; flex-direction: column; text-align: left; }
        .qr-option-title { font-size: 13px; font-weight: 600; color: var(--text); }
        .qr-option-desc { font-size: 11px; color: var(--text-3); margin-top: 1px; }
        .qr-info { font-size: 12px; color: var(--text-3); text-align: center; margin-bottom: 12px; line-height: 1.45; }
        .qr-copy-btn { width: 100%; padding: 12px; border: 1.5px solid var(--border); border-radius: 10px; background: var(--surface); color: var(--text); font-size: 14px; font-weight: 600; cursor: pointer; display: flex; align-items: center; justify-content: center; gap: 8px; transition: all 0.15s ease; }
        .qr-copy-btn:hover { border-color: var(--accent); background: var(--input-bg); }
        .qr-copy-btn.copied { border-color: #22c55e; color: #22c55e; }
      `}</style>
      <div className="qr-overlay" onClick={onClose}>
        <div className="qr-modal" onClick={e => e.stopPropagation()}>
          <div className="qr-header">
            <IconQrcode size={22} />
            <span className="qr-title">Экспорт: {name}</span>
            <button type="button" className="qr-close" onClick={onClose} aria-label="Закрыть">
              <IconX size={18} />
            </button>
          </div>

          <div className="qr-canvas-wrap">
            <canvas ref={canvasRef} style={{ display: 'block', borderRadius: 6 }} />
          </div>

          <div className="qr-options">
            <label className={`qr-option-item ${!hasVkToken ? 'disabled' : ''}`}>
              <input
                type="checkbox"
                checked={includeVkToken && hasVkToken}
                disabled={!hasVkToken}
                onChange={e => setIncludeVkToken(e.target.checked)}
              />
              <div className="qr-option-text">
                <span className="qr-option-title">Токен VK</span>
                <span className="qr-option-desc">
                  {hasVkToken
                    ? `Авторизация ${settings.vkUserName ? `(${settings.vkUserName})` : ''} без входа на телефоне`
                    : 'Не сохранён в Настройках ПК'}
                </span>
              </div>
            </label>

            <label className="qr-option-item">
              <input
                type="checkbox"
                checked={includeRouting}
                onChange={e => setIncludeRouting(e.target.checked)}
              />
              <div className="qr-option-text">
                <span className="qr-option-title">Маршрутизация</span>
                <span className="qr-option-desc">
                  {settings.routingMode === 'global' ? 'Глобальный режим' : 'Режим правил'}
                  {settings.bypassRuSites || settings.directRuSuffix ? ' + обход сайтов РФ' : ''}
                </span>
              </div>
            </label>

            <label className="qr-option-item">
              <input
                type="checkbox"
                checked={includeSettings}
                onChange={e => setIncludeSettings(e.target.checked)}
              />
              <div className="qr-option-text">
                <span className="qr-option-title">Общие настройки</span>
                <span className="qr-option-desc">
                  {power || settings.workersPerHash || 36} воркеров
                  {settings.dns?.length ? `, DNS ${settings.dns[0]}` : ''}
                  {settings.mtu ? `, MTU ${settings.mtu}` : ''}
                </span>
              </div>
            </label>
          </div>

          <div className="qr-info">
            Отсканируйте камерой в приложении <strong>CSQTT</strong> на телефоне (<span style={{ whiteSpace: 'nowrap' }}>+ &rarr; Сканировать QR</span>) или скопируйте ссылку.
          </div>

          <button
            type="button"
            className={`qr-copy-btn ${copied ? 'copied' : ''}`}
            onClick={handleCopy}
          >
            {copied ? <IconCheck size={18} /> : <IconCopy size={18} />}
            {copied ? 'Ссылка скопирована ✓' : 'Скопировать csqtt:// ссылку'}
          </button>
        </div>
      </div>
    </>
  );
}
