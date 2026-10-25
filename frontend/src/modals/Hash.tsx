import { useState } from 'react';
import { IconHash, IconX, IconSparkles, IconLoader2 } from '@tabler/icons-react';
import { GenerateVKCalls, GetVKStatus } from '../../wailsjs/go/backend/App';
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

export default function Hash({ hashes, onClose, onSave }: Props) {
  const [values, setValues] = useState<[string, string, string, string]>([...hashes] as [string, string, string, string]);
  const [generatingIndex, setGeneratingIndex] = useState<number | null>(null);

  const handleGenerateSingle = async (index: number) => {
    if (generatingIndex !== null) return;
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
        .hash-modal { background: var(--surface); border-radius: 14px; padding: 20px; width: 400px; max-width: 95vw; box-shadow: var(--shadow); border: 1px solid var(--border); animation: modal-in 0.3s ease-out; }
        .hash-header { display: flex; align-items: center; gap: 10px; margin-bottom: 18px; color: var(--text); }
        .hash-title { font-size: 16px; font-weight: 600; flex: 1; color: var(--text); }
        .hash-close { background: none; border: none; cursor: pointer; font-size: 18px; color: var(--text); line-height: 1; padding: 0; }
        .hash-row { display: flex; align-items: center; gap: 8px; margin-bottom: 10px; }
        .hash-input { flex: 1; padding: 11px 14px; border: 1.5px solid var(--input-border); border-radius: 10px; font-size: 14px; font-family: 'Geist', sans-serif; outline: none; margin-bottom: 0; box-sizing: border-box; color: var(--text); background: var(--input-bg); }
        .hash-input::placeholder { color: var(--text-4); }
        .hash-row-btn { display: flex; align-items: center; justify-content: center; width: 42px; height: 42px; flex-shrink: 0; border-radius: 10px; border: 1.5px solid var(--input-border); background: var(--input-bg); color: var(--accent); cursor: pointer; transition: all 0.15s ease; }
        .hash-row-btn:hover:not(:disabled) { background: rgba(37, 99, 235, 0.12); border-color: var(--accent); }
        .hash-row-btn:disabled { opacity: 0.5; cursor: not-allowed; }
        .hash-spin { animation: hash-spinner 0.8s linear infinite; }
        @keyframes hash-spinner { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }
        .hash-btn { width: 100%; padding: 13px; border: none; border-radius: 10px; background: var(--accent); color: var(--accent-fg); font-size: 14px; font-family: 'Geist', sans-serif; font-weight: 600; cursor: pointer; margin-top: 4px; }
      `}</style>
      <div className="hash-overlay">
        <div className="hash-modal" onClick={e => e.stopPropagation()}>
          <div className="hash-header">
            <IconHash stroke={2} size={22} />
            <span className="hash-title">Hash</span>
            <button type="button" className="hash-close" onClick={onClose} aria-label="Закрыть"><IconX size={18} /></button>
          </div>
          {values.map((v, i) => (
            <div className="hash-row" key={['hash-a', 'hash-b', 'hash-c', 'hash-d'][i]}>
              <input
                className="hash-input"
                placeholder={`Hash - ${i + 1}`}
                value={v}
                onChange={e => set(i, e.target.value)}
              />
              <button
                type="button"
                className="hash-row-btn"
                title={`Сгенерировать звонок в VK для слота #${i + 1}`}
                onClick={() => handleGenerateSingle(i)}
                disabled={generatingIndex !== null}
              >
                {generatingIndex === i ? (
                  <IconLoader2 size={18} className="hash-spin" />
                ) : (
                  <IconSparkles size={18} />
                )}
              </button>
            </div>
          ))}
          <button type="button" className="hash-btn" onClick={save}>Сохранить</button>
        </div>
      </div>
    </>
  );
}
