import { useQuery } from '@tanstack/react-query'
import { api, ApiError, type Session } from './api.ts'

export const sessionQuery = {
  queryKey: ['session'],
  queryFn: async (): Promise<Session | null> => {
    try {
      return await api<Session>('GET', '/api/session')
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) return null
      throw error
    }
  },
}

export function useShareOrigin(): string {
  return useQuery(sessionQuery).data?.share_origin ?? ''
}
