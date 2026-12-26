import { expect, test } from 'vitest'
import { fromPicker, isJunk } from './folders.ts'

const file = (name: string, webkitRelativePath = '') => ({ name, webkitRelativePath }) as File

test('files keep the folders they were in', () => {
  const picked = fromPicker([file('a.pdf', 'Finance/2025/a.pdf'), file('b.pdf', 'Finance/b.pdf')])
  expect(picked.map(({ path }) => path)).toEqual(['Finance/2025', 'Finance'])
})

test('system files are left out', () => {
  const junk = (name: string, path = '') => isJunk({ file: file(name), path })
  for (const name of ['.DS_Store', '._a.pdf', 'Icon\r', 'thumbs.db', '~$letter.docx', '.dropbox']) {
    expect(junk(name), name).toBe(true)
  }
  expect(junk('a.pdf', 'Dropbox/.dropbox.cache/old')).toBe(true)
  for (const name of ['a.pdf', 'Icon.png', '.env', 'my thumbs.db', 'dropbox.txt']) {
    expect(junk(name), name).toBe(false)
  }
})
