import { useEffect, useMemo, useState } from 'react'
import { api, type CallLogAPIKey, type IngestionSource, type RadioSet } from '../../lib/api'
import { fmtTime, getErrorMessage } from '../../lib/format'

function copyToClipboard(text: string) {
  navigator.clipboard.writeText(text).catch(console.error)
}

function scopeLabel(key: CallLogAPIKey, sources: IngestionSource[], radioSets: RadioSet[]): string {
  const sourceNames = key.sourceIds.map((id) => sources.find((source) => source.id === id)?.label || id)
  const setNames = key.radioSetIds.map((id) => radioSets.find((set) => set.id === id)?.name || id)
  if (sourceNames.length === 0 && setNames.length === 0) return 'All accessible calls'
  const parts: string[] = []
  if (sourceNames.length > 0) parts.push(`sources: ${sourceNames.join(', ')}`)
  if (setNames.length > 0) parts.push(`radio sets: ${setNames.join(', ')}`)
  return parts.join(' · ')
}

export function CallLogKeysPanel() {
  const [keys, setKeys] = useState<CallLogAPIKey[]>([])
  const [sources, setSources] = useState<IngestionSource[]>([])
  const [radioSets, setRadioSets] = useState<RadioSet[]>([])
  const [label, setLabel] = useState('')
  const [sourceIds, setSourceIds] = useState<string[]>([])
  const [radioSetIds, setRadioSetIds] = useState<string[]>([])
  const [createdSecret, setCreatedSecret] = useState('')
  const [loading, setLoading] = useState(true)
  const [scopeLoading, setScopeLoading] = useState(true)
  const [creating, setCreating] = useState(false)
  const [revokingID, setRevokingID] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [copied, setCopied] = useState(false)

  const sourceOptions = useMemo(
    () => [...sources].sort((a, b) => (a.label || a.id).localeCompare(b.label || b.id)),
    [sources],
  )

  async function refresh() {
    setLoading(true)
    setScopeLoading(true)
    setError('')
    const keysPromise = api.listCallLogKeys()
      .then((nextKeys) => {
        setKeys(nextKeys)
      })
      .catch((err) => {
        setError(getErrorMessage(err, 'Could not load Call Log API keys'))
      })
      .finally(() => {
        setLoading(false)
      })
    const scopePromise = Promise.all([
      api.ingestionSources(),
      api.radioSets(),
    ])
      .then(([nextSources, nextSets]) => {
        setSources(nextSources)
        setRadioSets(nextSets)
      })
      .catch((err) => {
        setError((prev) => prev || getErrorMessage(err, 'Could not load key scope options'))
      })
      .finally(() => {
        setScopeLoading(false)
      })
    await Promise.all([keysPromise, scopePromise])
  }

  useEffect(() => {
    void refresh()
  }, [])

  function toggleValue(values: string[], value: string, checked: boolean): string[] {
    if (checked) return values.includes(value) ? values : [...values, value]
    return values.filter((item) => item !== value)
  }

  async function createKey() {
    setCreating(true)
    setError('')
    setCopied(false)
    try {
      const created = await api.createCallLogKey({
        label: label.trim(),
        sourceIds,
        radioSetIds,
      })
      setCreatedSecret(created.apiKey || '')
      setLabel('')
      setSourceIds([])
      setRadioSetIds([])
      await refresh()
    } catch (err) {
      setError(getErrorMessage(err, 'Could not create Call Log API key'))
    } finally {
      setCreating(false)
    }
  }

  async function revokeKey(id: string) {
    setRevokingID(id)
    setError('')
    try {
      await api.revokeCallLogKey(id)
      setKeys((prev) => prev.filter((key) => key.id !== id))
    } catch (err) {
      setError(getErrorMessage(err, 'Could not revoke Call Log API key'))
    } finally {
      setRevokingID(null)
    }
  }

  return (
    <div className="border border-console-border rounded p-3 flex flex-col gap-3">
      <div className="flex items-start justify-between gap-3 flex-wrap">
        <div>
          <p className="console-label text-xs">CALL LOG API KEYS</p>
          <p className="text-[11px] text-console-muted mt-1 max-w-3xl">
            Read-only keys for alert watchers and Grok Voice workflows. They can search collected calls, poll new traffic, and fetch audio. Recorder upload keys stay separate.
          </p>
        </div>
        <button
          type="button"
          onClick={() => void refresh()}
          className="px-2 py-1 border border-console-border text-console-muted rounded text-[10px] hover:border-console-accent hover:text-console-accent"
          disabled={loading || scopeLoading}
        >
          {loading || scopeLoading ? 'LOADING...' : 'REFRESH'}
        </button>
      </div>

      {createdSecret && (
        <div className="border border-console-accent/60 rounded p-3 flex flex-col gap-2 bg-console-accent/5">
          <p className="console-label text-[10px]">COPY THIS KEY NOW</p>
          <p className="text-[11px] text-console-muted">The secret is shown once. Store it in the alert watcher or voice workflow that will poll the Call Log API.</p>
          <code className="text-[11px] break-all text-console-text">{createdSecret}</code>
          <div className="flex gap-2 flex-wrap">
            <button
              type="button"
              onClick={() => {
                copyToClipboard(createdSecret)
                setCopied(true)
              }}
              className="px-2 py-1 border border-console-accent text-console-accent rounded text-[10px] hover:bg-console-accent/10"
            >
              {copied ? 'COPIED' : 'COPY KEY'}
            </button>
            <button
              type="button"
              onClick={() => {
                setCreatedSecret('')
                setCopied(false)
              }}
              className="px-2 py-1 border border-console-accent/70 text-console-text rounded text-[10px] hover:border-console-accent hover:text-console-accent"
            >
              DISMISS
            </button>
          </div>
        </div>
      )}

      <div className="grid gap-2 md:grid-cols-[1fr_auto]">
        <input
          value={label}
          onChange={(event) => setLabel(event.target.value)}
          placeholder="Key label, e.g. Grok Voice alerts"
          className="bg-console-bg border border-console-border rounded px-2 py-1 text-xs outline-none focus:border-console-accent"
        />
        <button
          type="button"
          onClick={() => void createKey()}
          disabled={creating}
          className="px-2 py-1 border border-console-accent text-console-accent rounded text-[10px] hover:bg-console-accent/10 disabled:opacity-50"
        >
          {creating ? 'CREATING...' : 'CREATE KEY'}
        </button>
      </div>

      <div className="grid gap-3 md:grid-cols-2">
        <div className="flex flex-col gap-1">
          <p className="console-label text-[10px]">OPTIONAL SOURCE SCOPE</p>
          <p className="text-[10px] text-console-muted">Leave empty to allow every source this account can already hear.</p>
          <div className="max-h-32 overflow-auto border border-console-border rounded p-2 flex flex-col gap-1">
            {scopeLoading && sourceOptions.length === 0 && <span className="text-[10px] text-console-muted">Loading sources...</span>}
            {!scopeLoading && sourceOptions.length === 0 && <span className="text-[10px] text-console-muted">No sources available</span>}
            {sourceOptions.map((source) => (
              <label key={source.id} className="flex items-center gap-2 text-[10px]">
                <input
                  type="checkbox"
                  checked={sourceIds.includes(source.id)}
                  onChange={(event) => setSourceIds((prev) => toggleValue(prev, source.id, event.target.checked))}
                />
                <span className="truncate">{source.label || source.id}</span>
              </label>
            ))}
          </div>
        </div>
        <div className="flex flex-col gap-1">
          <p className="console-label text-[10px]">OPTIONAL RADIO SET SCOPE</p>
          <p className="text-[10px] text-console-muted">Leave empty to allow every talkgroup this account can already hear.</p>
          <div className="max-h-32 overflow-auto border border-console-border rounded p-2 flex flex-col gap-1">
            {scopeLoading && radioSets.length === 0 && <span className="text-[10px] text-console-muted">Loading radio sets...</span>}
            {!scopeLoading && radioSets.length === 0 && <span className="text-[10px] text-console-muted">No radio sets available</span>}
            {radioSets.map((set) => (
              <label key={set.id} className="flex items-center gap-2 text-[10px]">
                <input
                  type="checkbox"
                  checked={radioSetIds.includes(set.id)}
                  onChange={(event) => setRadioSetIds((prev) => toggleValue(prev, set.id, event.target.checked))}
                />
                <span className="truncate">{set.name}</span>
              </label>
            ))}
          </div>
        </div>
      </div>

      {error && <p className="text-[11px] text-console-error">{error}</p>}

      <div className="flex flex-col gap-2">
        {loading && keys.length === 0 && <p className="text-[11px] text-console-muted">Loading keys...</p>}
        {!loading && keys.length === 0 && <p className="text-[11px] text-console-muted">No Call Log API keys yet.</p>}
        {keys.map((key) => (
          <div key={key.id} className="flex items-center justify-between gap-3 rounded border border-console-border px-2 py-1.5">
            <div className="min-w-0 flex-1">
              <div className="text-xs text-console-text truncate">{key.label || 'Untitled key'}</div>
              <div className="text-[10px] text-console-muted break-all">{key.keyPrefix}…</div>
              <div className="text-[10px] text-console-muted tabular-nums">
                created {fmtTime(key.createdAt)}
                {key.lastUsedAt > 0 && ` · last used ${fmtTime(key.lastUsedAt)}`}
              </div>
              <div className="text-[10px] text-console-muted">{scopeLabel(key, sources, radioSets)}</div>
            </div>
            <button
              type="button"
              onClick={() => void revokeKey(key.id)}
              disabled={revokingID === key.id}
              className="px-2 py-1 border border-console-error rounded text-[10px] text-console-error hover:bg-console-error/10 disabled:opacity-50"
            >
              {revokingID === key.id ? 'REVOKING...' : 'REVOKE'}
            </button>
          </div>
        ))}
      </div>
    </div>
  )
}
