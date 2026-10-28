import { useCallback, useEffect, useRef } from 'react'
import { RequestGeneration } from './requestGeneration'

export function useRequestGuard(key: string) {
  const requests = useRef(new RequestGeneration())
  requests.current.select(key)
  useEffect(() => { requests.current.activate(); return () => requests.current.close() }, [])
  return useCallback(() => requests.current.begin(key), [key])
}
