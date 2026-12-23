import { useState, useEffect, useRef, useCallback } from 'react';
import {
  IconSettings2,
  IconHeartFilled,
  IconBug,
  IconAlertTriangle,
  IconExternalLink,
  IconBrandVk,
} from '@tabler/icons-react';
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
  SetBypassRuSites,
  GetVKAuthURL,
  StartInAppVKAuth,
  LoginVK,
  GetVKStatus,
  LogoutVK,
  SetRoutingMode,
  SetDirectDomains,
  SetDirectRuSuffix,
  GetDefaultDirectDomains,
  SetVKClientID,
  SetVKAutoAPI,
} from '../../wailsjs/go/backend/App';
import { BrowserOpenURL } from '../../wailsjs/runtime/runtime';
import { logStore } from '../lib/stores/logStore';
import { toastStore } from '../lib/stores/toastStore';
import './Settings.css';

export default function Settings() {
  const [settings, setSettings] = useState<AppSettings>(() => settingsStore.get());
  const [version, setVersion] = useState('...');
  const copiedTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [showObfsModal, setShowObfsModal] = useState(false);
  const [pendingObfsMode, setPendingObfsMode] = useState<'audio' | 'video'>('audio');
  const [vkInput, setVkInput] = useState('');
  const [showManualVk, setShowManualVk] = useState(false);
  const [vkLoading, setVkLoading] = useState(false);
  const [vkStatus, setVkStatus] = useState<{ authorized: boolean; userName?: string; userId?: number }>({ authorized: false });
  const [vkMode, setVkMode] = useState<'vkcalls' | 'kate' | 'custom'>(() => {
    if (settings.vkClientId === '2685278') return 'kate';
    if (!settings.vkClientId || settings.vkClientId === '7799655') return 'vkcalls';
    return 'custom';
  });
  const [customVkClientId, setCustomVkClientId] = useState(() => (!settings.vkClientId || settings.vkClientId === '7799655' || settings.vkClientId === '2685278' ? '' : settings.vkClientId));
  const [copiedReport, setCopiedReport] = useState(false);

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
            routingMode: (s.routingMode as 'rule' | 'global') ?? prev.routingMode,
            directDomains: s.directDomains ?? prev.directDomains,
            directRuSuffix: s.directRuSuffix ?? prev.directRuSuffix,
            vkToken: s.vkToken ?? prev.vkToken,
            vkCookie: s.vkCookie ?? prev.vkCookie,
            vkUserId: s.vkUserId ?? prev.vkUserId,
            vkUserName: s.vkUserName ?? prev.vkUserName,
            vkClientId: s.vkClientId ?? prev.vkClientId,
            vkAutoApi: s.vkAutoApi ?? prev.vkAutoApi,
            vkAuthMode: (s.vkAuthMode as AppSettings['vkAuthMode']) ?? prev.vkAuthMode ?? 'vkcalls',
            mtu: s.mtu ?? prev.mtu,
            workersPerHash: s.workersPerHash ?? prev.workersPerHash,
            blacklistTtl: s.blacklistTtl ?? prev.blacklistTtl,
            keepaliveInterval: s.keepaliveInterval ?? prev.keepaliveInterval,
            handshakeConcurrency: s.handshakeConcurrency ?? prev.handshakeConcurrency,
            autoAdapterReconnect: s.autoAdapterReconnect ?? prev.autoAdapterReconnect,
          };
          if (s.vkClientId === '2685278') {
            setVkMode('kate');
          } else if (s.vkClientId && s.vkClientId !== '7799655') {
            setVkMode('custom');
            setCustomVkClientId(s.vkClientId);
          } else {
            setVkMode('vkcalls');
          }
          settingsStore.save(next);
          return next;
        });
      }
    }).catch(() => { toastStore.show('Не удалось загрузить настройки', 3000); });
    GetVKStatus().then(st => {
      if (st) setVkStatus(st);
    }).catch(() => {});
    GetObfsAccepted().then(v => {
      setSettings(prev => {
        if (prev.obfsAccepted === v) return prev;
        const next = { ...prev, obfsAccepted: v };
        settingsStore.save(next);
        return next;
      });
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
    const mtuVal = settings.mtu || 1280;
    const wphVal = settings.workersPerHash || 9;
    const bttlVal = settings.blacklistTtl || 60;
    const kaVal = settings.keepaliveInterval || 15;
    const hcVal = settings.handshakeConcurrency || 3;
    const autoAdapt = settings.autoAdapterReconnect !== false ? 'да' : 'нет';
    const full = report + `\n## Settings\n- Mode: ${tMode}\n- Bypass RU: ${byRu}\n- Obfuscation: ${mode}\n- Obfs accepted: ${accepted}\n- Transport: ${transport}\n- AutoReconnect: ${autoRec}\n- BlockIPv6: ${blk6}\n- DNS: ${dnsStr}\n- Bypass: ${excludesStr}\n- MTU: ${mtuVal}\n- WorkersPerHash: ${wphVal}\n- BlacklistTTL: ${bttlVal}s\n- Keepalive: ${kaVal}s\n- HandshakeConcurrency: ${hcVal}\n- AutoAdapterReconnect: ${autoAdapt}\n`;
    await navigator.clipboard.writeText(full);
    setCopiedReport(true);
    if (copiedTimerRef.current) clearTimeout(copiedTimerRef.current);
    copiedTimerRef.current = setTimeout(() => setCopiedReport(false), 2000);
  };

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

  const handleSelectVkCalls = () => {
    setVkMode('vkcalls');
    update('vkClientId', '7799655');
    SetVKClientID('7799655');
  };

  const handleSelectKate = () => {
    setVkMode('kate');
    update('vkClientId', '2685278');
    SetVKClientID('2685278');
  };

  const handleSelectCustom = () => {
    setVkMode('custom');
    const idToUse = customVkClientId.trim();
    if (idToUse) {
      update('vkClientId', idToUse);
      SetVKClientID(idToUse);
    }
  };

  const handleCustomVkClientIdChange = (val: string) => {
    setCustomVkClientId(val);
    const trimmed = val.trim();
    update('vkClientId', trimmed);
    SetVKClientID(trimmed);
  };

  const handleInAppVKAuth = async () => {
    try {
      let targetId = '7799655';
      if (vkMode === 'kate') {
        targetId = '2685278';
      } else if (vkMode === 'custom') {
        targetId = customVkClientId.trim() || settings.vkClientId?.trim() || '';
        if (!targetId) {
          toastStore.show('Укажите ID приложения ВКонтакте', 3500);
          return;
        }
      }
      await SetVKClientID(targetId);
      update('vkClientId', targetId);

      setVkLoading(true);
      toastStore.show('Открыто окно авторизации VK...', 3500);
      const res = await StartInAppVKAuth();
      if (res && res.authorized) {
        setVkStatus(res);
        setVkInput('');
        toastStore.show(`Вход выполнен: ${res.userName || 'OK'}`, 4000);
      }
    } catch (e: any) {
      const msg = e?.message || String(e);
      toastStore.show(`Ошибка входа: ${msg}`, 4000);
    } finally {
      setVkLoading(false);
    }
  };

  const handleOpenVKAuth = async () => {
    try {
      let targetId = '7799655';
      if (vkMode === 'kate') {
        targetId = '2685278';
      } else if (vkMode === 'custom') {
        targetId = customVkClientId.trim() || settings.vkClientId?.trim() || '';
        if (!targetId) {
          toastStore.show('Укажите ID приложения ВКонтакте', 3500);
          return;
        }
      }
      const url = await GetVKAuthURL(targetId);
      await BrowserOpenURL(url);
      toastStore.show('Авторизуйтесь в браузере и вставьте ссылку сюда', 5000);
    } catch (e) {
      toastStore.show('Не удалось открыть ссылку авторизации', 3000);
    }
  };

  const handleConfirmVKLogin = async () => {
    if (!vkInput.trim()) return;
    setVkLoading(true);
    try {
      const res = await LoginVK(vkInput.trim());
      setVkStatus(res);
      setVkInput('');
      toastStore.show(`Вход выполнен: ${res.userName || 'OK'}`, 3000);
    } catch (e: any) {
      toastStore.show(`Ошибка входа: ${e?.message || e}`, 4000);
    } finally {
      setVkLoading(false);
    }
  };

  const handleVKLogout = async () => {
    await LogoutVK();
    setVkStatus({ authorized: false });
    toastStore.show('Вы вышли из ВКонтакте');
  };

  const handleResetDirectDomains = async () => {
    try {
      const defs = await GetDefaultDirectDomains();
      update('directDomains', defs);
      SetDirectDomains(defs);
      toastStore.show('Домены сброшены к рекомендуемым');
    } catch (e) {
      toastStore.show('Ошибка сброса доменов');
    }
  };

  return (
    <>
      <main className="settings-main">
        <div className="settings-card">
          <div className="settings-header">
            <div className="settings-header-title">
              <IconSettings2 stroke={2} size={20} />
              <span>Настройки</span>
            </div>
            <div className="settings-header-right">
              <span className="settings-ver-badge">v{version}</span>
            </div>
          </div>

          <div className="settings-scroll-area">
            <div className="settings-content">
              {/* СЕКЦИЯ 1: ОСНОВНЫЕ НАСТРОЙКИ */}
              <div className="settings-section-title">Основные</div>
              <div className="settings-group">
                <div className="st-row">
                  <span>Запускать при старте системы</span>
                  <button
                    type="button"
                    className={`st-toggle st-toggle--${settings.autoStart ? 'on' : 'off'}`}
                    aria-label={settings.autoStart ? 'Отключить автозапуск' : 'Включить автозапуск'}
                    onClick={() => {
                      const next = !settings.autoStart;
                      update('autoStart', next);
                      SetAutoStart(next);
                    }}
                  />
                </div>

                <div className="st-row">
                  <span>Режим работы</span>
                  <div className="st-segment">
                    <button
                      type="button"
                      className={`st-seg-btn${settings.tunnelMode !== 'proxy' ? ' st-seg-btn--active' : ''}`}
                      onClick={() => {
                        update('tunnelMode', 'tun');
                        SetTunnelMode('tun');
                      }}
                    >
                      TUN (VPN)
                    </button>
                    <button
                      type="button"
                      className={`st-seg-btn${settings.tunnelMode === 'proxy' ? ' st-seg-btn--active' : ''}`}
                      onClick={() => {
                        update('tunnelMode', 'proxy');
                        SetTunnelMode('proxy');
                      }}
                    >
                      SOCKS5
                    </button>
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
                  <span>Авто-переподключение <span className="st-subtext">при сбоях сети</span></span>
                  <button
                    type="button"
                    className={`st-toggle st-toggle--${settings.autoReconnect ? 'on' : 'off'}`}
                    aria-label={settings.autoReconnect ? 'Отключить авто-реконнект' : 'Включить авто-реконнект'}
                    onClick={() => {
                      const next = !settings.autoReconnect;
                      update('autoReconnect', next);
                      SetAutoReconnect(next);
                    }}
                  />
                </div>

                <div className="st-row">
                  <span>Блокировка IPv6 <span className="st-subtext">для защиты от утечек</span></span>
                  <button
                    type="button"
                    className={`st-toggle st-toggle--${settings.blockIPv6 ? 'on' : 'off'}`}
                    aria-label={settings.blockIPv6 ? 'Отключить блок IPv6' : 'Включить блок IPv6'}
                    onClick={() => {
                      const next = !settings.blockIPv6;
                      update('blockIPv6', next);
                      SetBlockIPv6(next);
                    }}
                  />
                </div>
              </div>

              {/* СЕКЦИЯ 2: ОБФУСКАЦИЯ И СЕТЬ */}
              <div className="settings-section-title">Обфускация и Сеть</div>
              <div className="settings-group">
                <div className="st-row">
                  <span>Режим обфускации {!settings.obfsAccepted && <span className="st-badge">только latest</span>}</span>
                  <div className="st-segment">
                    <button
                      type="button"
                      className={`st-seg-btn${settings.obfsMode === 'audio' ? ' st-seg-btn--active' : ''}`}
                      onClick={() => handleObfsClick('audio')}
                    >
                      Audio
                    </button>
                    <button
                      type="button"
                      className={`st-seg-btn${settings.obfsMode === 'video' ? ' st-seg-btn--active' : ''}`}
                      onClick={() => handleObfsClick('video')}
                    >
                      Video
                    </button>
                  </div>
                </div>

                <div className="st-row">
                  <span>Транспорт TURN</span>
                  <div className="st-segment">
                    <button
                      type="button"
                      className={`st-seg-btn${!settings.turnTcp ? ' st-seg-btn--active' : ''}`}
                      onClick={() => {
                        update('turnTcp', false);
                        SetTurnTCP(false);
                      }}
                    >
                      UDP
                    </button>
                    <button
                      type="button"
                      className={`st-seg-btn${settings.turnTcp ? ' st-seg-btn--active' : ''}`}
                      onClick={() => {
                        update('turnTcp', true);
                        SetTurnTCP(true);
                      }}
                    >
                      TCP
                    </button>
                  </div>
                </div>

                <div className="st-col">
                  <div className="st-col-header">
                    <span>DNS серверы <span className="st-subtext">через запятую</span></span>
                  </div>
                  <input
                    type="text"
                    className="st-input"
                    value={(settings.dns || ['1.1.1.1', '8.8.8.8']).join(', ')}
                    placeholder="1.1.1.1, 8.8.8.8"
                    onChange={e => {
                      const parts = e.target.value.split(',').map(s => s.trim()).filter(Boolean);
                      update('dns', parts);
                      SetDNS(parts);
                    }}
                  />
                </div>
              </div>

              {/* СЕКЦИЯ 3: ВКОНТАКТЕ */}
              <div className="settings-section-title">ВКонтакте</div>
              <div className="settings-group">
                <div className="st-row">
                  <span>
                    Режим получения TURN{' '}
                    <span className="st-subtext">
                      {settings.vkAuthMode === 'vkworkspace'
                        ? 'гость VK Workspace — без аккаунта VK и без хешей'
                        : 'ссылки / хеши звонков VK'}
                    </span>
                  </span>
                  <div className="st-segment">
                    <button
                      type="button"
                      className={`st-seg-btn${settings.vkAuthMode !== 'vkworkspace' ? ' st-seg-btn--active' : ''}`}
                      onClick={() => update('vkAuthMode', 'vkcalls')}
                      title="Классический режим через ссылки/хеши звонков ВКонтакте"
                    >
                      VK Звонки
                    </button>
                    <button
                      type="button"
                      className={`st-seg-btn${settings.vkAuthMode === 'vkworkspace' ? ' st-seg-btn--active' : ''}`}
                      onClick={() => update('vkAuthMode', 'vkworkspace')}
                      title="Гостевой режим VK Workspace / MyTeam — работает без хешей и без аккаунта VK"
                    >
                      VK Workspace ✨
                    </button>
                  </div>
                </div>

                <div className="st-col">
                  <div className="st-col-header">
                    <span>Авторизация ВКонтакте <span className="st-subtext">для звонков</span></span>
                    {vkStatus.authorized ? (
                      <span style={{ color: '#22c55e', fontSize: '12px', fontWeight: 600 }}>
                        {vkStatus.userName ? `✓ ${vkStatus.userName}` : '✓ Авторизован'}
                      </span>
                    ) : (
                      <span style={{ color: 'var(--text-3)', fontSize: '12px' }}>Не авторизован</span>
                    )}
                  </div>

                  <div style={{ display: 'flex', gap: '6px', alignItems: 'center', marginBottom: '10px' }}>
                    <div className="st-segment" style={{ flex: 1 }}>
                      <button
                        type="button"
                        className={`st-seg-btn${vkMode === 'vkcalls' ? ' st-seg-btn--active' : ''}`}
                        onClick={handleSelectVkCalls}
                        title="Официальное приложение VK Звонки (App ID 7799655) — рекомендуется"
                      >
                        VK Звонки ✨
                      </button>
                      <button
                        type="button"
                        className={`st-seg-btn${vkMode === 'kate' ? ' st-seg-btn--active' : ''}`}
                        onClick={handleSelectKate}
                        title="Kate Mobile (App ID 2685278)"
                      >
                        Kate Mobile
                      </button>
                      <button
                        type="button"
                        className={`st-seg-btn${vkMode === 'custom' ? ' st-seg-btn--active' : ''}`}
                        onClick={handleSelectCustom}
                        title="Указать свой Client ID приложения ВКонтакте"
                      >
                        Свой App ID
                      </button>
                    </div>
                  </div>

                  {vkMode === 'custom' && (
                    <div style={{ marginBottom: '10px' }}>
                      <input
                        type="text"
                        className="st-input"
                        placeholder="Введите Client ID (например, 7799655)"
                        value={customVkClientId}
                        onChange={e => handleCustomVkClientIdChange(e.target.value)}
                      />
                    </div>
                  )}

                  {!vkStatus.authorized ? (
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
                      <button
                        type="button"
                        className="st-action"
                        style={{
                          background: '#2787f5',
                          color: '#ffffff',
                          borderColor: 'transparent',
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'center',
                          gap: '8px',
                          fontWeight: 600,
                        }}
                        onClick={handleInAppVKAuth}
                        disabled={vkLoading}
                        title="Авторизоваться через VK прямо в приложении без копирования ссылок"
                      >
                        <IconBrandVk size={18} />
                        {vkLoading ? 'Ожидание авторизации...' : 'Войти через VK (в приложении)'}
                      </button>

                      <div style={{ display: 'flex', justifyContent: 'center' }}>
                        <button
                          type="button"
                          style={{
                            background: 'none',
                            border: 'none',
                            color: 'var(--text-4)',
                            fontSize: '12px',
                            cursor: 'pointer',
                            textDecoration: 'underline',
                          }}
                          onClick={() => setShowManualVk(v => !v)}
                        >
                          {showManualVk ? 'Скрыть ручной ввод токена' : 'Ручной ввод ссылки / токена'}
                        </button>
                      </div>

                      {showManualVk && (
                        <div style={{ display: 'flex', flexDirection: 'column', gap: '8px', paddingTop: '4px' }}>
                          <button
                            type="button"
                            className="st-action"
                            style={{ background: 'var(--surface-2)', color: 'var(--text)' }}
                            onClick={handleOpenVKAuth}
                          >
                            <IconExternalLink size={14} />
                            Открыть в браузере
                          </button>
                          <div style={{ display: 'flex', gap: '6px' }}>
                            <input
                              type="text"
                              className="st-input"
                              placeholder="Вставьте ссылку, токен или cookie (remixsid=...)"
                              value={vkInput}
                              onChange={e => setVkInput(e.target.value)}
                              style={{ flex: 1, marginBottom: 0 }}
                            />
                            <button
                              type="button"
                              className="st-seg-btn st-seg-btn--active"
                              onClick={handleConfirmVKLogin}
                              disabled={vkLoading}
                            >
                              {vkLoading ? '...' : 'OK'}
                            </button>
                          </div>
                        </div>
                      )}
                    </div>
                  ) : (
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                      <span className="st-subtext">
                        Клиент: {settings.vkClientId === '7799655' || !settings.vkClientId ? 'VK Звонки (7799655)' : settings.vkClientId === '2685278' ? 'Kate Mobile (2685278)' : `App ID ${settings.vkClientId}`}
                      </span>
                      <button type="button" className="st-seg-btn" onClick={handleVKLogout}>
                        Выйти из VK
                      </button>
                    </div>
                  )}
                </div>

                <div className="st-row">
                  <span>Авто-API звонков (VK Ru / OK) <span className="st-subtext">api.vk.ru → calls.okcdn.ru и авто-хэши</span></span>
                  <button
                    type="button"
                    className={`st-toggle st-toggle--${settings.vkAutoApi ? 'on' : 'off'}`}
                    aria-label={settings.vkAutoApi ? 'Отключить авто-API звонков' : 'Включить авто-API звонков'}
                    onClick={() => {
                      const next = !settings.vkAutoApi;
                      update('vkAutoApi', next);
                      SetVKAutoAPI(next);
                    }}
                  >
                    <span className="st-toggle-knob" />
                  </button>
                </div>
              </div>

              {/* СЕКЦИЯ 4: МАРШРУТИЗАЦИЯ И ИСКЛЮЧЕНИЯ */}
              <div className="settings-section-title">Маршрутизация и Исключения</div>
              <div className="settings-group">
                <div className="st-row">
                  <span>Режим правил</span>
                  <div className="st-segment">
                    <button
                      type="button"
                      className={`st-seg-btn${settings.routingMode !== 'global' ? ' st-seg-btn--active' : ''}`}
                      onClick={() => {
                        update('routingMode', 'rule');
                        SetRoutingMode('rule');
                      }}
                    >
                      По правилам (Smart)
                    </button>
                    <button
                      type="button"
                      className={`st-seg-btn${settings.routingMode === 'global' ? ' st-seg-btn--active' : ''}`}
                      onClick={() => {
                        update('routingMode', 'global');
                        SetRoutingMode('global');
                      }}
                    >
                      Глобальный
                    </button>
                  </div>
                </div>

                <div className="st-row">
                  <span>Сайты РФ по чистому IP <span className="st-subtext">мимо VPN (БС напрямую)</span></span>
                  <button
                    type="button"
                    className={`st-toggle st-toggle--${settings.bypassRuSites !== false ? 'on' : 'off'}`}
                    aria-label={settings.bypassRuSites !== false ? 'Отключить прямой доступ к РФ' : 'Включить прямой доступ к РФ'}
                    onClick={() => {
                      const next = settings.bypassRuSites === false;
                      update('bypassRuSites', next);
                      SetBypassRuSites(next);
                    }}
                  />
                </div>

                <div className="st-row">
                  <span>Все домены *.ru, *.рф напрямую <span className="st-subtext">мимо VPN (в режиме SOCKS5)</span></span>
                  <button
                    type="button"
                    className={`st-toggle st-toggle--${settings.directRuSuffix !== false ? 'on' : 'off'}`}
                    onClick={() => {
                      const next = settings.directRuSuffix === false;
                      update('directRuSuffix', next);
                      SetDirectRuSuffix(next);
                    }}
                  />
                </div>

                <div className="st-col">
                  <div className="st-col-header">
                    <span>Прямые домены (Bypass / Direct) <span className="st-subtext">построчно</span></span>
                    <button
                      type="button"
                      style={{ background: 'none', border: 'none', color: 'var(--accent)', cursor: 'pointer', fontSize: '12px' }}
                      onClick={handleResetDirectDomains}
                    >
                      Сбросить к рекомендуемым
                    </button>
                  </div>
                  <textarea
                    className="st-textarea"
                    rows={4}
                    value={(settings.directDomains || []).join('\n')}
                    placeholder="yandex.ru&#10;*.ozon.ru&#10;*.ozone.ru&#10;*.vk.com&#10;gosuslugi.ru&#10;sberbank.ru"
                    onChange={e => {
                      const parts = e.target.value.split('\n').map(s => s.trim()).filter(Boolean);
                      update('directDomains', parts);
                      SetDirectDomains(parts);
                    }}
                  />
                </div>

                <div className="st-col">
                  <div className="st-col-header">
                    <span>Обход VPN (Bypass CIDR) <span className="st-subtext">построчно</span></span>
                    <div style={{ display: 'flex', gap: '8px' }}>
                      <button
                        type="button"
                        style={{ background: 'none', border: 'none', color: 'var(--accent)', cursor: 'pointer', fontSize: '12px' }}
                        onClick={() => {
                          const ozonCIDR = '185.73.192.0/22';
                          const cur = settings.customExcludes || [];
                          if (!cur.includes(ozonCIDR)) {
                            const next = [...cur, ozonCIDR];
                            update('customExcludes', next);
                            SetCustomExcludes(next);
                            toastStore.show('Подсеть Ozon добавлена в исключения');
                          } else {
                            toastStore.show('Подсеть Ozon уже в списке');
                          }
                        }}
                      >
                        + Ozon CIDR
                      </button>
                      <button
                        type="button"
                        style={{ background: 'none', border: 'none', color: 'var(--accent)', cursor: 'pointer', fontSize: '12px' }}
                        onClick={() => {
                          const wbCIDR = '185.89.12.0/22';
                          const cur = settings.customExcludes || [];
                          if (!cur.includes(wbCIDR)) {
                            const next = [...cur, wbCIDR];
                            update('customExcludes', next);
                            SetCustomExcludes(next);
                            toastStore.show('Подсеть Wildberries добавлена');
                          } else {
                            toastStore.show('Подсеть Wildberries уже в списке');
                          }
                        }}
                      >
                        + Wildberries CIDR
                      </button>
                    </div>
                  </div>
                  <textarea
                    className="st-textarea"
                    rows={2}
                    value={(settings.customExcludes || []).join('\n')}
                    placeholder="185.73.192.0/22&#10;192.168.1.0/24"
                    onChange={e => {
                      const parts = e.target.value.split('\n').map(s => s.trim()).filter(Boolean);
                      update('customExcludes', parts);
                      SetCustomExcludes(parts);
                    }}
                  />
                </div>
              </div>

              {/* СЕКЦИЯ 5: ТОНКАЯ НАСТРОЙКА СЕТИ И ПРОИЗВОДИТЕЛЬНОСТЬ */}
              <div className="settings-section-title">Тонкая настройка сети и производительность</div>
              <div className="settings-group">
                <div className="st-row">
                  <span>Мощность (воркеров) на хэш <span className="st-subtext">по умолчанию (1–27)</span></span>
                  <input
                    type="number"
                    className="st-input"
                    style={{ width: '80px', textAlign: 'center', padding: '4px 8px' }}
                    value={settings.workersPerHash ?? 9}
                    min={1}
                    max={27}
                    onChange={e => {
                      const v = Math.min(27, Math.max(1, parseInt(e.target.value, 10) || 9));
                      update('workersPerHash', v);
                    }}
                  />
                </div>

                <div className="st-row">
                  <span>MTU туннеля <span className="st-subtext">1200–1500 (стандарт 1280)</span></span>
                  <input
                    type="number"
                    className="st-input"
                    style={{ width: '80px', textAlign: 'center', padding: '4px 8px' }}
                    value={settings.mtu ?? 1280}
                    min={1200}
                    max={1500}
                    onChange={e => {
                      const v = Math.min(1500, Math.max(1200, parseInt(e.target.value, 10) || 1280));
                      update('mtu', v);
                    }}
                  />
                </div>

                <div className="st-row">
                  <span>Таймаут бана сбойного узла <span className="st-subtext">секунд (10–600)</span></span>
                  <input
                    type="number"
                    className="st-input"
                    style={{ width: '80px', textAlign: 'center', padding: '4px 8px' }}
                    value={settings.blacklistTtl ?? 60}
                    min={10}
                    max={600}
                    onChange={e => {
                      const v = Math.min(600, Math.max(10, parseInt(e.target.value, 10) || 60));
                      update('blacklistTtl', v);
                    }}
                  />
                </div>

                <div className="st-row">
                  <span>Интервал Keepalive <span className="st-subtext">секунд (5–60)</span></span>
                  <input
                    type="number"
                    className="st-input"
                    style={{ width: '80px', textAlign: 'center', padding: '4px 8px' }}
                    value={settings.keepaliveInterval ?? 15}
                    min={5}
                    max={60}
                    onChange={e => {
                      const v = Math.min(60, Math.max(5, parseInt(e.target.value, 10) || 15));
                      update('keepaliveInterval', v);
                    }}
                  />
                </div>

                <div className="st-row">
                  <span>Параллельные рукопожатия DTLS <span className="st-subtext">потоков (1–10)</span></span>
                  <input
                    type="number"
                    className="st-input"
                    style={{ width: '80px', textAlign: 'center', padding: '4px 8px' }}
                    value={settings.handshakeConcurrency ?? 3}
                    min={1}
                    max={10}
                    onChange={e => {
                      const v = Math.min(10, Math.max(1, parseInt(e.target.value, 10) || 3));
                      update('handshakeConcurrency', v);
                    }}
                  />
                </div>

                <div className="st-row">
                  <span>Автопереподключение при смене сети <span className="st-subtext">Wi-Fi / USB модем</span></span>
                  <button
                    type="button"
                    className={`st-toggle st-toggle--${settings.autoAdapterReconnect !== false ? 'on' : 'off'}`}
                    aria-label={settings.autoAdapterReconnect !== false ? 'Отключить автореконнект при смене сети' : 'Включить автореконнект при смене сети'}
                    onClick={() => {
                      const next = settings.autoAdapterReconnect === false;
                      update('autoAdapterReconnect', next);
                    }}
                  />
                </div>
              </div>

              {/* СЕКЦИЯ 6: О ПРОГРАММЕ */}
              <div className="settings-info-card">
                <div className="st-info">
                  <div className="st-info-name">PWDTT</div>
                  <div className="st-info-ver">v{version}</div>
                </div>

                <div className="st-actions">
                  <button
                    type="button"
                    className={`st-action${copiedReport ? ' st-action--copied' : ''}`}
                    onClick={handleReport}
                  >
                    <IconBug size={14} />
                    {copiedReport ? 'Скопировано!' : 'Скопировать отчёт об ошибке'}
                  </button>
                </div>

                <button
                  type="button"
                  className="st-donate"
                  onClick={() => BrowserOpenURL('https://pay.cloudtips.ru/p/1ea077ba')}
                >
                  <IconHeartFilled size={16} />
                  Поддержать проект
                </button>
              </div>
            </div>
          </div>
        </div>
      </main>

      {/* Модальное окно подтверждения видео-обфускации */}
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
              <button type="button" className="st-obfs-btn st-obfs-btn--cancel" onClick={() => setShowObfsModal(false)}>
                Отмена
              </button>
              <button type="button" className="st-obfs-btn st-obfs-btn--accept" onClick={handleObfsAccept}>
                Принимаю
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  );
}
