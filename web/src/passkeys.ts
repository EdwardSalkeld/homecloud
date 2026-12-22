import {
  startAuthentication,
  startRegistration,
  type PublicKeyCredentialCreationOptionsJSON,
  type PublicKeyCredentialRequestOptionsJSON,
} from '@simplewebauthn/browser'
import { api, ApiError } from './api.ts'

async function ceremony<T>(run: () => Promise<T>): Promise<T> {
  try {
    return await run()
  } catch (error) {
    const name = error instanceof Error ? error.name : ''
    if (name === 'NotAllowedError' || name === 'AbortError') {
      throw new ApiError(0, 'Cancelled, or it took too long. Try again.')
    }
    if (name === 'InvalidStateError') {
      throw new ApiError(0, 'This device already has a passkey for Homecloud.')
    }
    throw error
  }
}

export async function logIn() {
  const optionsJSON = await api<PublicKeyCredentialRequestOptionsJSON>(
    'POST',
    '/api/auth/login/begin',
  )
  const credential = await ceremony(() => startAuthentication({ optionsJSON }))
  await api('POST', '/api/auth/login/finish', credential)
}

async function register(path: string, label: string, token?: string) {
  const optionsJSON = await api<PublicKeyCredentialCreationOptionsJSON>('POST', `${path}/begin`, {
    token,
  })
  const credential = await ceremony(() => startRegistration({ optionsJSON }))
  await api('POST', `${path}/finish`, { token, label, credential })
}

export const enrol = (token: string, label: string) => register('/api/auth/enrol', label, token)
export const addPasskey = (label: string) => register('/api/passkeys', label)
