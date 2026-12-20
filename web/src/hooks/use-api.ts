"use client"

import { useCallback, useEffect, useRef, useState } from "react"
import { message, request } from "@/lib/talon"

function load<T>(path: string, signal: AbortSignal) {
  return request<T>(path, { signal })
}

export function useApi<T>(path: string | null, interval = 0, loader = load<T>) {
  const [result, setResult] = useState<{ key: string, data?: T, error?: string }>()
  const [revision, setRevision] = useState(0)
  const refresh = useCallback(() => setRevision((n) => n + 1), [])
  useEffect(() => {
    if (!path) return
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    const key = path
    async function update() {
      try {
        const data = await loader(key, controller.signal)
        if (!controller.signal.aborted) setResult({ key, data })
      } catch (error) {
        if (!controller.signal.aborted) setResult({ key, error: message(error) })
      }
      if (interval && !controller.signal.aborted) timer = setTimeout(update, interval)
    }
    void update()
    return () => {
      controller.abort()
      clearTimeout(timer)
    }
  }, [path, interval, revision, loader])
  const current = result?.key === path ? result : undefined
  return { ...current, refresh, loading: Boolean(path && !current) }
}

export function useAction() {
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState("")
  const lock = useRef(false)
  async function run(action: () => Promise<void>, success = "") {
    if (lock.current) return
    lock.current = true
    setBusy(true)
    setNotice("")
    try {
      await action()
      if (success) setNotice(success)
    } catch (error) {
      setNotice(message(error))
    } finally {
      lock.current = false
      setBusy(false)
    }
  }
  return { run, busy, notice, setNotice }
}
