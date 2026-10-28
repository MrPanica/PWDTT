import { useEffect, useRef, useState } from 'react';
import QRCode from 'qrcode';
import { IconQrcode, IconX, IconCopy, IconCheck } from '@tabler/icons-react';
import { toastStore } from '../lib/stores/toastStore';

interface Props {
  name: string;
  host: string;
  password: string;
  hashes: string[];
  power?: number;
  onClose: () => void;
}

export function buildCsqttUrl(host: string, password: string, hashes: string[], power?: number): string {
  const lastColon = host.lastIndexOf(':');
  const ip = lastColon !== -1 ? host.slice(0, lastColon) : host;
  const port = lastColon !== -1 ? host.slice(lastColon + 1) : '56000';

  const cleanHashes = hashes.map(h => h.trim()).filter(Boolean);
  const hashParam = cleanHashes.length > 0 ? `&hashes=${cleanHashes.join('+')}` : '';
  const powerParam = power ? `&workers=${power}` : '';

  return `csqtt://connect?v=2&host=${encodeURIComponent(ip)}&peer=${port}&password=${encodeURIComponent(password)}${hashParam}${powerParam}`;
}

export default function ExportQrModal({ name, host, password, hashes, power, onClose }: Props) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [copied, setCopied] = useState(false);
  const url = buildCsqttUrl(host, password, hashes, power);

  useEffect(() => {
    if (canvasRef.current) {
      QRCode.toCanvas(canvasRef.current, url, {
        width: 240,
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
        .qr-modal { background: var(--surface); border-radius: 14px; padding: 22px; width: 360px; max-width: 95vw; box-shadow: var(--shadow); border: 1px solid var(--border); animation: modal-in 0.25s ease-out; display: flex; flex-direction: column; align-items: center; }
        .qr-header { display: flex; align-items: center; justify-content: space-between; width: 100%; margin-bottom: 14px; color: var(--text); }
        .qr-title { font-size: 16px; font-weight: 600; flex: 1; margin-left: 8px; color: var(--text); }
        .qr-close { background: none; border: none; cursor: pointer; color: var(--text-4); padding: 4px; border-radius: 6px; display: flex; align-items: center; }
        .qr-close:hover { color: var(--text); }
        .qr-canvas-wrap { background: #ffffff; padding: 12px; border-radius: 12px; box-shadow: 0 4px 14px rgba(0,0,0,0.12); margin-bottom: 14px; display: flex; align-items: center; justify-content: center; }
        .qr-info { font-size: 13px; color: var(--text-3); text-align: center; margin-bottom: 14px; line-height: 1.45; }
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
