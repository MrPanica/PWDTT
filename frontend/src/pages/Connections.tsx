import { useState, useEffect, useRef, useMemo } from 'react';
import {
  IconSearch,
  IconRefresh,
  IconArrowDown,
  IconArrowUp,
  IconShieldCheck,
  IconArrowRight,
  IconWorld,
  IconTerminal2
} from '@tabler/icons-react';
import { GetConnectionsSnapshot } from '../../wailsjs/go/backend/App';
import type { ConnectionInfo, TrafficStats } from '../lib/types';
import './Connections.css';

type RouteFilter = 'ALL' | 'TUNNEL' | 'DIRECT' | 'LOCAL';

function formatSpeed(bytesPerSec: number): string {
  if (!bytesPerSec || bytesPerSec <= 0) return '0 Б/с';
  if (bytesPerSec < 1024) return `${bytesPerSec} Б/с`;
  if (bytesPerSec < 1024 * 1024) return `${(bytesPerSec / 1024).toFixed(1)} КБ/с`;
  return `${(bytesPerSec / (1024 * 1024)).toFixed(2)} МБ/с`;
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 Б';
  if (bytes < 1024) return `${bytes} Б`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} КБ`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} МБ`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} ГБ`;
}

export default function Connections() {
  const [connections, setConnections] = useState<ConnectionInfo[]>([]);
  const [stats, setStats] = useState<TrafficStats>({
    downloadSpeed: 0,
    uploadSpeed: 0,
    totalRx: 0,
    totalTx: 0,
    tunnelActive: false,
    totalConns: 0,
    tunnelConns: 0,
    directConns: 0,
    localConns: 0,
  });
  const [loading, setLoading] = useState(false);
  const [search, setSearch] = useState('');
  const [routeFilter, setRouteFilter] = useState<RouteFilter>('ALL');
  const [onlyEstablished, setOnlyEstablished] = useState(true);
  const isMountedRef = useRef(true);

  const fetchSnapshot = async () => {
    try {
      const snap = await GetConnectionsSnapshot();
      if (!isMountedRef.current || !snap) return;
      if (snap.stats) {
        setStats(snap.stats);
      }
      if (snap.connections) {
        setConnections(snap.connections);
      }
    } catch {
      // Ignored during background polling
    }
  };

  useEffect(() => {
    isMountedRef.current = true;
    setLoading(true);
    fetchSnapshot().finally(() => setLoading(false));

    const timer = setInterval(() => {
      fetchSnapshot();
    }, 1500);

    return () => {
      isMountedRef.current = false;
      clearInterval(timer);
    };
  }, []);

  const handleManualRefresh = () => {
    setLoading(true);
    fetchSnapshot().finally(() => setLoading(false));
  };

  const filteredConnections = useMemo(() => {
    return connections.filter(c => {
      if (onlyEstablished && c.protocol === 'TCP' && c.state !== 'ESTABLISHED') {
        return false;
      }

      if (routeFilter === 'TUNNEL' && c.route !== 'tunnel') return false;
      if (routeFilter === 'DIRECT' && c.route !== 'direct') return false;
      if (routeFilter === 'LOCAL' && c.route !== 'local') return false;

      if (search.trim()) {
        const q = search.toLowerCase().trim();
        const matchesProc = c.process.toLowerCase().includes(q);
        const matchesRemote = c.remoteAddr.toLowerCase().includes(q);
        const matchesLocal = c.localAddr.toLowerCase().includes(q);
        const matchesReason = c.routeReason.toLowerCase().includes(q);
        const matchesPID = String(c.pid).includes(q);
        const matchesHost = !!c.remoteHost && c.remoteHost.toLowerCase().includes(q);
        if (!matchesProc && !matchesRemote && !matchesLocal && !matchesReason && !matchesPID && !matchesHost) {
          return false;
        }
      }

      return true;
    });
  }, [connections, routeFilter, onlyEstablished, search]);

  return (
    <main className="conns-main">
      <div className="conns-card">
        {/* Speed & Stats Summary */}
        <div className="conns-stats-bar">
          <div className="speed-group">
            <div className="speed-item" title="Входящая скорость">
              <span className="speed-icon-down"><IconArrowDown size={18} stroke={2.5} /></span>
              <span className="speed-val">{formatSpeed(stats.downloadSpeed)}</span>
              <span className="speed-total" title="Всего скачано за сессию">({formatBytes(stats.totalRx)})</span>
            </div>
            <div className="speed-item" title="Исходящая скорость">
              <span className="speed-icon-up"><IconArrowUp size={18} stroke={2.5} /></span>
              <span className="speed-val">{formatSpeed(stats.uploadSpeed)}</span>
              <span className="speed-total" title="Всего отдано за сессию">({formatBytes(stats.totalTx)})</span>
            </div>
          </div>

          <div className="summary-badges">
            <span className="sum-badge sum-badge--tunnel" title="Соединения через VPN">
              🟣 Туннель: {stats.tunnelConns}
            </span>
            <span className="sum-badge sum-badge--direct" title="Соединения в обход VPN (напрямую)">
              🟢 Напрямую: {stats.directConns}
            </span>
            <span className="sum-badge sum-badge--total" title="Всего сетевых соединений">
              Всего: {stats.totalConns}
            </span>
          </div>
        </div>

        {/* Toolbar */}
        <div className="conns-toolbar">
          <div className="conns-search-wrap">
            <input
              type="text"
              className="conns-search-input"
              placeholder="Поиск процесса, IP или порта..."
              value={search}
              onChange={e => setSearch(e.target.value)}
            />
            <IconSearch size={15} className="conns-search-icon" />
          </div>

          <div className="filter-group">
            {(['ALL', 'TUNNEL', 'DIRECT', 'LOCAL'] as RouteFilter[]).map(rf => (
              <button
                type="button"
                key={rf}
                className={`filter-btn${routeFilter === rf ? ' filter-btn--active' : ''}`}
                onClick={() => setRouteFilter(rf)}
              >
                {rf === 'ALL' && 'Все'}
                {rf === 'TUNNEL' && 'Туннель'}
                {rf === 'DIRECT' && 'Напрямую'}
                {rf === 'LOCAL' && 'Локально'}
              </button>
            ))}
          </div>

          <div className="conns-toolbar-right">
            <button
              type="button"
              className={`filter-btn${onlyEstablished ? ' filter-btn--active' : ''}`}
              onClick={() => setOnlyEstablished(prev => !prev)}
              title="Показывать только установленные соединения"
            >
              {onlyEstablished ? 'Активные (ESTAB)' : 'Все состояния'}
            </button>

            <button
              type="button"
              className="icon-btn"
              onClick={handleManualRefresh}
              title="Обновить список"
              disabled={loading}
            >
              <IconRefresh size={16} stroke={2} style={{ animation: loading ? 'spin 0.8s linear infinite' : undefined }} />
            </button>
          </div>
        </div>

        {/* Connections List */}
        <div className="conns-table-wrap">
          {filteredConnections.length === 0 ? (
            <div className="conns-empty">
              <IconWorld size={32} stroke={1.5} style={{ opacity: 0.5 }} />
              <span>{connections.length === 0 ? 'Нет активных соединений...' : 'Ничего не найдено по фильтрам'}</span>
            </div>
          ) : (
            <table className="conns-table">
              <thead>
                <tr>
                  <th>Процесс / Приложение</th>
                  <th>Протокол</th>
                  <th>Локальный адрес</th>
                  <th>Хост / Назначение</th>
                  <th>Маршрут (Трафик)</th>
                  <th>Статус</th>
                </tr>
              </thead>
              <tbody>
                {filteredConnections.map((c, idx) => (
                  <tr key={`${c.pid}-${c.localAddr}-${c.remoteAddr}-${idx}`}>
                    <td>
                      <div className="proc-col">
                        <IconTerminal2 size={14} style={{ opacity: 0.6, flexShrink: 0 }} />
                        <span className="proc-name" title={c.process}>{c.process}</span>
                        <span className="proc-pid">{c.pid}</span>
                      </div>
                    </td>
                    <td>
                      <span className="proto-badge">{c.protocol}</span>
                    </td>
                    <td>
                      <span className="addr-text">{c.localAddr}</span>
                    </td>
                    <td>
                      <div className="dest-wrap">
                        {c.remoteHost ? (
                          <>
                            <span className="dest-domain" title={c.remoteHost}>
                              {c.remoteHost}
                            </span>
                            <span className="dest-subtext" title={c.remoteAddr}>
                              {c.remoteAddr}
                            </span>
                          </>
                        ) : (
                          <span className="dest-domain" title={c.remoteAddr}>
                            {c.remoteAddr}
                          </span>
                        )}
                      </div>
                    </td>
                    <td>
                      {c.route === 'tunnel' && (
                        <span className="route-badge route-badge--tunnel" title={c.routeReason}>
                          <IconShieldCheck size={13} stroke={2.5} />
                          Туннель (VPN)
                        </span>
                      )}
                      {c.route === 'direct' && (
                        <span className="route-badge route-badge--direct" title={c.routeReason}>
                          <IconArrowRight size={13} stroke={2.5} />
                          Напрямую
                        </span>
                      )}
                      {c.route === 'local' && (
                        <span className="route-badge route-badge--local" title={c.routeReason}>
                          Локально
                        </span>
                      )}
                    </td>
                    <td>
                      <span className={`state-tag${c.state === 'ESTABLISHED' ? ' state-tag--estab' : ''}`}>
                        {c.state === 'ESTABLISHED' ? '● ESTAB' : c.state}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>
    </main>
  );
}
