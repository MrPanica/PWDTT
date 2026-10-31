import { useState } from 'react';
import {
  IconHash,
  IconX,
  IconSparkles,
  IconLoader2,
  IconCheck,
  IconAlertCircle,
  IconShieldCheck,
} from '@tabler/icons-react';
import { GenerateVKCalls, GetVKStatus, CheckVKHashes } from '../../wailsjs/go/backend/App';
import { toastStore } from '../lib/stores/toastStore';

const normalize = (v: string) => {
  const idx = v.toLowerCase().indexOf('/call/join/');
  if (idx !== -1) v = v.slice(idx + '/call/join/'.length);
  return v.split(/[?#/]/)[0].trim();
};

interface Props {
  hashes: [string, string, string, string];
  onClose: () => void;
  onSave: (hashes: [string, string, string, string]) => void;
}

type HashStatusItem = {
  status: 'valid' | 'invalid' | 'unavailable';
  message?: string;
};

export default function Hash({ hashes, onClose, onSave }: Props) {
  const [values, setValues] = useState<[string, string, string, string]>([...hashes] as [string, string, string, string]);
  const [generatingIndex, setGeneratingIndex] = useState<number | null>(null);
  const [isChecking, setIsChecking] = useState(false);
  const [statuses, setStatuses] = useState<Array<HashStatusItem | null>>([null, null, null, null]);

  const handleGenerateSingle = async (index: number) => {
    if (generatingIndex !== null || isChecking) return;
    setGeneratingIndex(index);
    try {
      const status = await GetVKStatus();
      if (!status?.authorized) {
        toastStore.show('Сначала выполните вход через VK в Настройках ⚙', 4000);
        return;
      }
      toastStore.show(`Создаём звонок VK для слота #${index + 1}...`, 2000);
      const newHashes = await GenerateVKCalls(1);
      if (newHashes && newHashes.length > 0 && newHashes[0]) {
        const hash = normalize(newHashes[0]);
        set(index, hash);
        toastStore.show(`Хеш #${index + 1} обновлен!`, 2500);
      } else {
        toastStore.show('Не удалось получить ссылку на звонок', 3500);
      }
    } catch (e: any) {
      toastStore.show(`Ошибка создания: ${e?.message || e}`, 4000);
    } finally {
      setGeneratingIndex(null);
    }
  };

  const set = (i: number, v: string) => {
    const next = [...values] as [string, string, string, string];
    next[i] = v;
    setValues(next);
    setStatuses(prev => {
      const n = [...prev];
      n[i] = null;
      return n;
    });
  };

  const activeHashesCount = values.map(normalize).filter(v => v.length >= 16).length;

  const handleCheck = async () => {
    if (isChecking) return;
    const normalized = values.map(normalize);
    const toCheck = normalized.filter(v => v.length >= 16);
    if (toCheck.length === 0) {
      toastStore.show('Укажите хотя бы один хеш длиной от 16 символов', 3000);
      return;
    }

    setIsChecking(true);
    try {
      toastStore.show(`Проверяем хеши (${toCheck.length} шт.)...`, 2000);
      const results = await CheckVKHashes(normalized);
      const nextStatuses = [...statuses];
      let validCount = 0;
      let invalidCount = 0;

      results.forEach((r, idx) => {
        const rawVal = normalized[idx];
        if (!rawVal) {
          nextStatuses[idx] = null;
        } else if (rawVal.length < 16) {
          nextStatuses[idx] = { status: 'invalid', message: 'Минимум 16 символов' };
          invalidCount++;
        } else {
          nextStatuses[idx] = {
            status: (r.status as 'valid' | 'invalid' | 'unavailable') || 'unavailable',
            message: r.message,
          };
          if (r.status === 'valid') validCount++;
          else if (r.status === 'invalid') invalidCount++;
        }
      });

      setStatuses(nextStatuses);
      if (invalidCount === 0 && validCount > 0) {
        toastStore.show(`Все проверенные хеши активны (${validCount} шт.)!`, 3000);
      } else if (invalidCount > 0) {
        toastStore.show(`Проверка завершена: активных — ${validCount}, недействительных — ${invalidCount}`, 4000);
      } else {
        toastStore.show('Проверка завершена', 2500);
      }
    } catch (e: any) {
      toastStore.show(`Ошибка проверки: ${e?.message || e}`, 4000);
    } finally {
      setIsChecking(false);
    }
  };

  const save = () => {
    const normalized = values.map(normalize) as [string, string, string, string];
    const nonEmpty = normalized.filter(v => v !== '');
    if (new Set(nonEmpty).size !== nonEmpty.length) {
      toastStore.show('Обнаружены дублирующиеся хеши');
      return;
    }
    onSave(normalized);
    onClose();
  };

  return (
    <>
      <style>{`
        .hash-overlay { position: fixed; inset: 0; background: var(--overlay-bg); backdrop-filter: blur(4px); display: flex; align-items: center; justify-content: center; z-index: 200; animation: overlay-in 0.3s ease-out; }
        .hash-modal { background: var(--surface); border-radius: 14px; padding: 20px; width: 440px; max-width: 95vw; box-shadow: var(--shadow); border: 1px solid var(--border); animation: modal-in 0.3s ease-out; }
        .hash-header { display: flex; align-items: center; gap: 10px; margin-bottom: 16px; color: var(--text); }
        .hash-title { font-size: 16px; font-weight: 600; flex: 1; color: var(--text); }
        .hash-close { background: none; border: none; cursor: pointer; font-size: 18px; color: var(--text); line-height: 1; padding: 0; }
        .hash-item { margin-bottom: 10px; }
        .hash-row { display: flex; align-items: center; gap: 8px; position: relative; }
        .hash-input { flex: 1; padding: 11px 36px 11px 14px; border: 1.5px solid var(--input-border); border-radius: 10px; font-size: 13px; font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; outline: none; margin-bottom: 0; box-sizing: border-box; color: var(--text); background: var(--input-bg); transition: border-color 0.15s ease; }
        .hash-input:focus { border-color: var(--accent); }
        .hash-input-valid { border-color: #22c55e !important; }
        .hash-input-invalid { border-color: #ef4444 !important; }
        .hash-input::placeholder { color: var(--text-4); font-family: 'Geist', sans-serif; }
        .hash-status-icon { position: absolute; right: 50px; display: flex; align-items: center; justify-content: center; pointer-events: none; }
        .hash-status-icon-valid { color: #22c55e; }
        .hash-status-icon-invalid { color: #ef4444; }
        .hash-status-icon-warn { color: #f59e0b; }
        .hash-row-btn { display: flex; align-items: center; justify-content: center; width: 42px; height: 42px; flex-shrink: 0; border-radius: 10px; border: 1.5px solid var(--input-border); background: var(--input-bg); color: var(--accent); cursor: pointer; transition: all 0.15s ease; }
        .hash-row-btn:hover:not(:disabled) { background: rgba(37, 99, 235, 0.12); border-color: var(--accent); }
        .hash-row-btn:disabled { opacity: 0.5; cursor: not-allowed; }
        .hash-spin { animation: hash-spinner 0.8s linear infinite; }
        @keyframes hash-spinner { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }
        .hash-status-text { font-size: 11px; margin-top: 3px; padding-left: 4px; }
        .hash-text-valid { color: #22c55e; font-weight: 500; }
        .hash-text-invalid { color: #ef4444; font-weight: 500; }
        .hash-text-warn { color: #f59e0b; }
        .hash-actions { display: flex; gap: 10px; margin-top: 14px; }
        .hash-btn { flex: 1; padding: 12px; border: none; border-radius: 10px; font-size: 13px; font-family: 'Geist', sans-serif; font-weight: 600; cursor: pointer; display: flex; align-items: center; justify-content: center; gap: 6px; transition: all 0.15s ease; }
        .hash-btn:disabled { opacity: 0.5; cursor: not-allowed; }
        .hash-btn-secondary { background: var(--bg-2, #e5e7eb); color: var(--text); border: 1.5px solid var(--border); }
        .hash-btn-secondary:hover:not(:disabled) { background: var(--bg-3, #d1d5db); }
        .hash-btn-primary { background: var(--accent); color: var(--accent-fg); }
        .hash-btn-primary:hover:not(:disabled) { filter: brightness(1.08); }
      `}</style>
      <div className="hash-overlay">
        <div className="hash-modal" onClick={e => e.stopPropagation()}>
          <div className="hash-header">
            <IconHash stroke={2} size={22} />
            <span className="hash-title">VK Хеши</span>
            <button type="button" className="hash-close" onClick={onClose} aria-label="Закрыть"><IconX size={18} /></button>
          </div>
          {values.map((v, i) => {
            const norm = normalize(v);
            const isShort = norm.length > 0 && norm.length < 16;
            const st = statuses[i];
            const isInvalid = st?.status === 'invalid';
            const isValid = st?.status === 'valid';
            const isWarn = st?.status === 'unavailable';

            let inputClass = 'hash-input';
            if (isValid) inputClass += ' hash-input-valid';
            else if (isInvalid || isShort) inputClass += ' hash-input-invalid';

            return (
              <div className="hash-item" key={['hash-a', 'hash-b', 'hash-c', 'hash-d'][i]}>
                <div className="hash-row">
                  <input
                    className={inputClass}
                    placeholder={`Hash - ${i + 1} или ссылка`}
                    value={v}
                    onChange={e => set(i, e.target.value)}
                    disabled={isChecking}
                  />
                  {isValid && (
                    <span title="Активен" className="hash-status-icon hash-status-icon-valid">
                      <IconCheck size={18} stroke={2.5} />
                    </span>
                  )}
                  {(isInvalid || isShort) && (
                    <span title={st?.message || 'Минимум 16 символов'} className="hash-status-icon hash-status-icon-invalid">
                      <IconX size={18} stroke={2.5} />
                    </span>
                  )}
                  {isWarn && (
                    <span title={st?.message || 'Не удалось проверить'} className="hash-status-icon hash-status-icon-warn">
                      <IconAlertCircle size={18} />
                    </span>
                  )}
                  <button
                    type="button"
                    className="hash-row-btn"
                    title={`Сгенерировать звонок в VK для слота #${i + 1}`}
                    onClick={() => handleGenerateSingle(i)}
                    disabled={generatingIndex !== null || isChecking}
                  >
                    {generatingIndex === i ? (
                      <IconLoader2 size={18} className="hash-spin" />
                    ) : (
                      <IconSparkles size={18} />
                    )}
                  </button>
                </div>
                {isValid && <div className="hash-status-text hash-text-valid">✓ Активен</div>}
                {isInvalid && (
                  <div className="hash-status-text hash-text-invalid">
                    ✕ {st?.message || 'Хеш недействителен'}
                  </div>
                )}
                {isWarn && (
                  <div className="hash-status-text hash-text-warn">
                    ⚠ {st?.message || 'Не удалось проверить'}
                  </div>
                )}
                {!st && isShort && (
                  <div className="hash-status-text hash-text-invalid">
                    Минимум 16 символов
                  </div>
                )}
              </div>
            );
          })}
          <div className="hash-actions">
            <button
              type="button"
              className="hash-btn hash-btn-secondary"
              onClick={handleCheck}
              disabled={isChecking || generatingIndex !== null || activeHashesCount === 0}
              title={activeHashesCount === 0 ? 'Укажите хотя бы один хеш от 16 символов' : 'Проверить доступность хешей через VK Calls'}
            >
              {isChecking ? (
                <>
                  <IconLoader2 size={16} className="hash-spin" />
                  <span>Проверяем...</span>
                </>
              ) : (
                <>
                  <IconShieldCheck size={16} />
                  <span>Проверить ({activeHashesCount})</span>
                </>
              )}
            </button>
            <button
              type="button"
              className="hash-btn hash-btn-primary"
              onClick={save}
              disabled={isChecking}
            >
              Сохранить
            </button>
          </div>
        </div>
      </div>
    </>
  );
}
