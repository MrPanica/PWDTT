import { useState, useEffect, useRef, useCallback } from 'react';
import { IconSettings2, IconX, IconHeartFilled, IconBug, IconAlertTriangle } from '@tabler/icons-react';
import { settingsStore } from '../lib/store';
import type { AppSettings } from '../lib/types';
import { 
  SetAutoStart, 
  GetVersion, 
  GenerateReport, 
  GetObfsAccepted, 
  SetObfsAccepted, 
  SetObfsMode,
  GetSettings,
  SaveSettings,
  SetCustomExcludes,
  SetDNS,
  SetAutoReconnect,
  SetBlockIPv6,
  SetTurnTCP,
  SetTunnelMode,
  SetProxyPort,
  SetBypassRuSites
} from '../../wailsjs/go/backend/App';
import { BrowserOpenURL } from '../../wailsjs/runtime/runtime';
import { logStore } from '../lib/stores/logStore';
import { toastStore } from '../lib/stores/toastStore';
import './Settings.css';

interface Props {
  onClose: () => void;
}

export default function Settings({ onClose }: Props) {
  const [settings, setSettings] = useState<AppSettings>(() => settingsStore.get());
  const [version, setVersion] = useState('...');
  const copiedTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [showObfsModal, setShowObfsModal] = useState(false);
  const [pendingObfsMode, setPendingObfsMode] = useState<'audio' | 'video'>('audio');

  const update = useCallback(<K extends keyof AppSettings>(key: K, value: AppSettings[K]) => {
    setSettings(s => {
      const next = { ...s, [key]: value };
      settingsStore.save(next);
      SaveSettings(next as any).catch(() => {});
      return next;
    });
  }, []);

  useEffect(() => {
    return () => { if (copiedTimerRef.current) clearTimeout(copiedTimerRef.current); };
  }, []);

  useEffect(() => {
    GetSettings().then(s => {
      if (s) {
        setSettings(prev => {
          const next: AppSettings = {
            ...prev,
            autoStart: s.autoStart ?? prev.autoStart,
            obfsMode: (s.obfsMode as 'audio' | 'video') ?? prev.obfsMode,
            obfsAccepted: s.obfsAccepted ?? prev.obfsAccepted,
            turnTcp: s.turnTcp ?? prev.turnTcp,
            customExcludes: s.customExcludes ?? prev.customExcludes,
            dns: s.dns ?? prev.dns,
            autoReconnect: s.autoReconnect ?? prev.autoReconnect,
            blockIPv6: s.blockIPv6 ?? prev.blockIPv6,
            tunnelMode: (s.tunnelMode as 'tun' | 'proxy') ?? prev.tunnelMode,
            proxyPort: s.proxyPort ?? prev.proxyPort,
            bypassRuSites: s.bypassRuSites ?? prev.bypassRuSites,
          };
          settingsStore.save(next);
          return next;
        });
      }
    }).catch(() => { toastStore.show('Не удалось загрузить настройки', 3000); });
    GetObfsAccepted().then(v => {
      update('obfsAccepted', v);
    }).catch(() => {});
    GetVersion().then(setVersion).catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const handleReport = async () => {
    const logs = logStore.getAll();
    const report = await GenerateReport(logs.map(e => ({
      level: e.level,
      message: e.message,
      time: e.time,
      count: e.count,
    })));
    const mode = settings.obfsMode || 'audio';
    const accepted = settings.obfsAccepted ? 'да' : 'нет';
    const transport = settings.turnTcp ? 'TCP' : 'UDP';
    const autoRec = settings.autoReconnect ? 'да' : 'нет';
    const blk6 = settings.blockIPv6 ? 'да' : 'нет';
    const dnsStr = (settings.dns || []).join(', ');
    const excludesStr = (settings.customExcludes || []).join(', ');
    const tMode = settings.tunnelMode || 'tun';
    const byRu = settings.bypassRuSites !== false ? 'да' : 'нет';
    const full = report + `\n## Settings\n- Mode: ${tMode}\n- Bypass RU: ${byRu}\n- Obfuscation: ${mode}\n- Obfs accepted: ${accepted}\n- Transport: ${transport}\n- AutoReconnect: ${autoRec}\n- BlockIPv6: ${blk6}\n- DNS: ${dnsStr}\n- Bypass: ${excludesStr}\n`;
    await navigator.clipboard.writeText(full);
    setCopiedReport(true);
    if (copiedTimerRef.current) clearTimeout(copiedTimerRef.current);
    copiedTimerRef.current = setTimeout(() => setCopiedReport(false), 2000);
  };

  const [copiedReport, setCopiedReport] = useState(false);

  const handleObfsClick = async (mode: 'audio' | 'video') => {
    if (settings.obfsAccepted) {
      update('obfsMode', mode);
      await SetObfsMode(mode);
    } else {
      setPendingObfsMode(mode);
      setShowObfsModal(true);
    }
  };

  const handleObfsAccept = async () => {
    try {
      await SetObfsAccepted(true);
      await SetObfsMode(pendingObfsMode);
      update('obfsAccepted', true);
      update('obfsMode', pendingObfsMode);
      setShowObfsModal(false);
    } catch (e) {
      toastStore.show('Не удалось сохранить настройки', 3000);
    }
  };

  return (
    <>
      <div className="st-overlay" onClick={onClose}>
        <div className="st-modal" onClick={e => e.stopPropagation()}>
          <div className="st-header">
            <IconSettings2 stroke={2} size={20} />
            <span className="st-title">Настройки</span>
            <button type="button" className="st-close" onClick={onClose} aria-label="Закрыть"><IconX size={18} /></button>
          </div>

          <div className="st-row">
            <span>Запускать при старте</span>
            <button type="button" className={`st-toggle st-toggle--${settings.autoStart ? 'on' : 'off'}`} aria-label={settings.autoStart ? 'Отключить автозапуск' : 'Включить автозапуск'} onClick={() => {
              const next = !settings.autoStart;
              update('autoStart', next);
              SetAutoStart(next);
            }} />
          </div>

          <div className="st-row">
            <span>Режим обфускации {!settings.obfsAccepted && <span className="st-badge">только latest</span>}</span>
            <div className="st-segment">
              <button type="button" className={`st-seg-btn${settings.obfsMode === 'audio' ? ' st-seg-btn--active' : ''}`} onClick={() => handleObfsClick('audio')}>Audio</button>
              <button type="button" className={`st-seg-btn${settings.obfsMode === 'video' ? ' st-seg-btn--active' : ''}`} onClick={() => handleObfsClick('video')}>Video</button>
            </div>
          </div>

          <div className="st-row">
            <span>Транспорт TURN</span>
            <div className="st-segment">
              <button type="button" className={`st-seg-btn${!settings.turnTcp ? ' st-seg-btn--active' : ''}`} onClick={() => {
                update('turnTcp', false);
                SetTurnTCP(false);
              }}>UDP</button>
              <button type="button" className={`st-seg-btn${settings.turnTcp ? ' st-seg-btn--active' : ''}`} onClick={() => {
                update('turnTcp', true);
                SetTurnTCP(true);
              }}>TCP</button>
            </div>
          </div>

          <div className="st-row">
            <span>Авто-переподключение <span className="st-subtext">при сбоях</span></span>
            <button type="button" className={`st-toggle st-toggle--${settings.autoReconnect ? 'on' : 'off'}`} aria-label={settings.autoReconnect ? 'Отключить авто-реконнект' : 'Включить авто-реконнект'} onClick={() => {
              const next = !settings.autoReconnect;
              update('autoReconnect', next);
              SetAutoReconnect(next);
            }} />
          </div>

          <div className="st-row">
            <span>Режим работы</span>
            <div className="st-segment">
              <button type="button" className={`st-seg-btn${settings.tunnelMode !== 'proxy' ? ' st-seg-btn--active' : ''}`} onClick={() => {
                update('tunnelMode', 'tun');
                SetTunnelMode('tun');
              }}>TUN (VPN)</button>
              <button type="button" className={`st-seg-btn${settings.tunnelMode === 'proxy' ? ' st-seg-btn--active' : ''}`} onClick={() => {
                update('tunnelMode', 'proxy');
                SetTunnelMode('proxy');
              }}>SOCKS5</button>
            </div>
          </div>

          {settings.tunnelMode === 'proxy' && (
            <div className="st-row">
              <span>Порт SOCKS5 / HTTP <span className="st-subtext">127.0.0.1:порт</span></span>
              <input
                type="number"
                className="st-input"
                style={{ width: '90px', textAlign: 'center', padding: '4px 8px' }}
                value={settings.proxyPort || 10808}
                min={1024}
                max={65535}
                onChange={e => {
                  const p = parseInt(e.target.value, 10) || 10808;
                  update('proxyPort', p);
                  SetProxyPort(p);
                }}
              />
            </div>
          )}

          <div className="st-row">
            <span>Сайты РФ по чистому IP <span className="st-subtext">мимо VPN (БС напрямую)</span></span>
            <button type="button" className={`st-toggle st-toggle--${settings.bypassRuSites !== false ? 'on' : 'off'}`} aria-label={settings.bypassRuSites !== false ? 'Отключить прямой доступ к РФ' : 'Включить прямой доступ к РФ'} onClick={() => {
              const next = settings.bypassRuSites === false;
              update('bypassRuSites', next);
              SetBypassRuSites(next);
            }} />
          </div>

          <div className="st-row">
            <span>Блокировка IPv6 <span className="st-subtext">от утечек</span></span>
            <button type="button" className={`st-toggle st-toggle--${settings.blockIPv6 ? 'on' : 'off'}`} aria-label={settings.blockIPv6 ? 'Отключить блок IPv6' : 'Включить блок IPv6'} onClick={() => {
              const next = !settings.blockIPv6;
              update('blockIPv6', next);
              SetBlockIPv6(next);
            }} />
          </div>

          <div className="st-col">
            <div className="st-col-header">
              <span>DNS серверы <span className="st-subtext">через запятую</span></span>
            </div>
            <input
              type="text"
              className="st-input"
              value={(settings.dns || ['77.88.8.8', '1.1.1.1']).join(', ')}
              placeholder="77.88.8.8, 1.1.1.1"
              onChange={e => {
                const parts = e.target.value.split(',').map(s => s.trim()).filter(Boolean);
                update('dns', parts);
                SetDNS(parts);
              }}
            />
          </div>

          <div className="st-col">
            <div className="st-col-header">
              <span>Обход VPN (Bypass CIDR) <span className="st-subtext">построчно</span></span>
            </div>
            <textarea
              className="st-textarea"
              rows={2}
              value={(settings.customExcludes || ['198.51.100.0/24']).join('\n')}
              placeholder="198.51.100.0/24&#10;192.168.1.0/24"
              onChange={e => {
                const parts = e.target.value.split('\n').map(s => s.trim()).filter(Boolean);
                update('customExcludes', parts);
                SetCustomExcludes(parts);
              }}
            />
          </div>

          <div className="st-info">
            <div className="st-info-name">PWDTT</div>
            <div className="st-info-ver">v{version}</div>
          </div>

          <div className="st-actions">
            <button type="button" className={`st-action${copiedReport ? ' st-action--copied' : ''}`} onClick={handleReport}>
              <IconBug size={14} />
              {copiedReport ? 'Скопировано!' : 'Отчёт'}
            </button>
          </div>

          <button type="button" className="st-donate" onClick={() => BrowserOpenURL('https://pay.cloudtips.ru/p/1ea077ba')}>
            <IconHeartFilled size={16} />
            Поддержать проект
          </button>
        </div>
      </div>

      {showObfsModal && (
        <div className="st-overlay" onClick={() => setShowObfsModal(false)}>
          <div className="st-modal st-obfs-modal" onClick={e => e.stopPropagation()}>
            <div className="st-obfs-icon">
              <IconAlertTriangle size={32} />
            </div>
            <div className="st-obfs-title">Режим обфускации</div>
            <div className="st-obfs-text">
              Обфускация поддерживается только на последней версии сервера WDTT.
              При использовании на старых серверах соединение может не состояться.
              Если вы не уверены в совместимости, рекомендуется использовать режим "Audio".
            </div>
            <div className="st-obfs-text st-obfs-disclaimer">
              Разработчик не несёт ответственности за проблемы при использовании на несовместимых серверах.
            </div>
            <div className="st-obfs-actions">
              <button type="button" className="st-obfs-btn st-obfs-btn--cancel" onClick={() => setShowObfsModal(false)}>Отмена</button>
              <button type="button" className="st-obfs-btn st-obfs-btn--accept" onClick={handleObfsAccept}>Принимаю</button>
            </div>
          </div>
        </div>
      )}
    </>
  );
}
