import { execFileSync } from 'node:child_process'
import { mkdirSync, readFileSync, rmSync, utimesSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { expect, test as base, type Page } from '@playwright/test'

let client = 0

const test = base.extend<{ page: Page }>({
  page: async ({ page }, use) => {
    const problems: string[] = []
    page.on('console', (message) => {
      // Browsers log every refused request; the tests cause some on purpose.
      if (message.type() === 'error' && !message.text().startsWith('Failed to load resource')) {
        problems.push(message.text())
      }
    })
    page.on('pageerror', (error) => problems.push(String(error)))
    // Each test is a different client to the login rate limit.
    const address = `192.0.2.${++client}`
    await page.route('**/api/auth/**', (route, request) =>
      route.continue({ headers: { ...request.headers(), 'x-real-ip': address } }),
    )
    const devtools = await page.context().newCDPSession(page)
    await devtools.send('WebAuthn.enable')
    await devtools.send('WebAuthn.addVirtualAuthenticator', {
      options: {
        protocol: 'ctap2',
        transport: 'internal',
        hasResidentKey: true,
        hasUserVerification: true,
        isUserVerified: true,
        automaticPresenceSimulation: true,
      },
    })
    await use(page)
    expect(problems).toEqual([])
  },
})

function homecloud(...command: string[]): string {
  return execFileSync('../homecloud', command, {
    encoding: 'utf8',
    env: {
      ...process.env,
      HOMECLOUD_ORIGIN: 'http://localhost:8094',
      HOMECLOUD_SHARE_ORIGIN: 'https://share.example.test',
    },
  })
}

const enrolmentLink = () => /http\S+/.exec(homecloud('enrol'))![0]

async function enrol(page: Page) {
  await page.goto(enrolmentLink())
  await page.getByRole('button', { name: 'Register passkey' }).click()
  await expect(page.getByRole('heading', { name: 'Files' })).toBeVisible()
}

const file = (name: string, contents: string) => ({
  name,
  mimeType: 'text/plain',
  buffer: Buffer.from(contents),
})

async function upload(page: Page, ...files: ReturnType<typeof file>[]) {
  await page.getByLabel('Choose files to upload').setInputFiles(files)
}

const row = (page: Page, name: string) =>
  page.getByRole('main').getByRole('listitem').filter({ hasText: name })

test('log in, out and in again with a passkey', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('button', { name: 'Log in with a passkey' })).toBeVisible()

  const link = enrolmentLink()
  await page.goto(link)
  await page.getByLabel('Name for this passkey').fill('Test device')
  await page.getByRole('button', { name: 'Register passkey' }).click()
  await expect(page.getByRole('heading', { name: 'Files' })).toBeVisible()
  expect(page.url()).not.toContain('#')

  await page.getByRole('link', { name: 'Settings' }).click()
  await expect(row(page, 'Test device')).toContainText('used for this login')
  await page.getByRole('button', { name: 'Log out' }).click()
  await page.getByRole('button', { name: 'Log in with a passkey' }).click()
  await expect(row(page, 'Test device')).toBeVisible()

  await page.goto('about:blank')
  await page.goto(link)
  await page.getByRole('button', { name: 'Register passkey' }).click()
  await expect(page.getByRole('alert')).toHaveText(
    'This link has expired or has already been used.',
  )
})

test('a passkey this server does not know is refused', async ({ page }) => {
  await enrol(page)
  await page.getByRole('link', { name: 'Settings' }).click()
  const mine = row(page, 'used for this login')
  await mine.getByRole('button', { name: 'Remove' }).click()
  await page.getByRole('button', { name: 'Log in with a passkey' }).click()
  await expect(page.getByRole('alert')).toHaveText("That passkey wasn't accepted.")
})

test('upload, organise, search and download', async ({ page }) => {
  await enrol(page)
  const main = page.getByRole('main')
  await page.getByRole('button', { name: 'New folder' }).click()
  await page.getByLabel('Name').fill('Household')
  await page.getByRole('button', { name: 'Open folder' }).click()
  await expect(page.getByText('This folder is empty')).toBeVisible()
  await upload(page, file('Boiler manual.txt', 'turn it off'), file('empty.txt', ''))
  await expect(row(page, 'Boiler manual.txt')).toBeVisible()
  await expect(row(page, 'empty.txt')).toBeVisible()

  const sort = page.getByRole('group', { name: 'Sort files' })
  const first = main.getByRole('listitem').first()
  await sort.getByRole('button', { name: 'Size' }).click()
  await expect(first).toContainText('Boiler manual.txt')
  await page.setViewportSize({ width: 390, height: 844 })
  await sort.getByRole('button', { name: /Size/ }).click()
  await expect(first).toContainText('empty.txt')
  await sort.getByRole('button', { name: 'Name' }).click()
  await expect(first).toContainText('Boiler manual.txt')

  const downloading = page.waitForEvent('download')
  await page.getByRole('link', { name: 'Download Boiler manual.txt' }).click()
  const download = await downloading
  expect(download.suggestedFilename()).toBe('Boiler manual.txt')
  expect(readFileSync(await download.path(), 'utf8')).toBe('turn it off')

  await main.getByRole('button', { name: /^Boiler manual/ }).click()
  await page.getByLabel('Note').fill('serviced in May')
  await page.getByLabel('Name', { exact: true }).fill('Boiler guide.txt')
  await page.getByRole('button', { name: 'Save changes' }).click()
  await expect(row(page, 'Boiler guide.txt')).toContainText('serviced in May')

  await page.getByPlaceholder('Search files').fill('serviced')
  await expect(page.getByRole('heading', { name: 'Results for “serviced”' })).toBeVisible()
  await expect(row(page, 'Boiler guide.txt')).toContainText('Household')

  await page.goto('/?folder=Household')
  await page.getByRole('button', { name: 'Rename or delete folder' }).click()
  await page.getByLabel('Folder path').fill('Home/Manuals')
  await page.getByRole('button', { name: 'Save changes' }).click()
  await expect(row(page, 'Boiler guide.txt')).toBeVisible()
  await expect(page).toHaveURL(/Home%2FManuals/)
})

test('uploads with a problem ask what to do', async ({ page }) => {
  await enrol(page)
  const uploads = page.getByRole('region', { name: 'Uploads' })
  await upload(page, file('twice.txt', 'one'))
  await expect(uploads).toContainText('Uploads finished')
  await uploads.getByRole('button', { name: 'Clear' }).click()

  await upload(page, file('twice.txt', 'two'))
  await expect(uploads).toContainText('A different file with this name is already in Files.')
  await uploads.getByRole('button', { name: 'Keep both' }).click()
  await expect(row(page, 'twice (2).txt')).toBeVisible()

  await upload(page, file('huge.bin', 'x'.repeat(1_000_001)))
  await expect(uploads).toContainText('Too big. Files can be up to 1.0 MB.')
})

test('share a file and revoke the link', async ({ page }) => {
  await enrol(page)
  await upload(page, file('shared.txt', 'hello'))
  await row(page, 'shared.txt').getByRole('button').click()
  await page.getByLabel('Lasts').selectOption('1 day')
  await page.getByLabel('Title shown in chats').fill('Christmas quiz')
  await page.getByRole('button', { name: 'Create link' }).click()
  await expect(page.getByLabel('Link to shared.txt')).toHaveValue(
    /^https:\/\/share\.example\.test\/[\w-]{22}$/,
  )
  await expect(page.getByRole('dialog')).toContainText('Christmas quiz')
  await expect(page.getByRole('dialog')).toContainText(/Expires \d+ \w+ \d{4}/)
  await page.getByRole('button', { name: 'Close' }).click()
  await expect(row(page, 'shared.txt')).toContainText('Shared')

  await page.getByRole('link', { name: 'Links' }).click()
  await page.getByRole('button', { name: 'Revoke' }).click()
  await expect(page.getByText('No active links')).toBeVisible()
})

test('delete, undo, restore and delete for good', async ({ page }) => {
  await enrol(page)
  await upload(page, file('doomed.txt', 'bye'))
  const trash = async () => {
    await row(page, 'doomed.txt').getByRole('button').click()
    await page.getByRole('button', { name: 'Move to trash' }).click()
    await expect(row(page, 'doomed.txt')).toHaveCount(0)
  }
  await trash()
  await page.getByRole('button', { name: 'Undo' }).click()
  await expect(row(page, 'doomed.txt')).toBeVisible()

  await trash()
  await page.getByRole('link', { name: 'Trash' }).click()
  await expect(row(page, 'doomed.txt')).toContainText('deleted for good on')
  await row(page, 'doomed.txt').getByRole('button', { name: 'Delete now' }).click()
  await page.getByRole('button', { name: 'Delete for good' }).click()
  await expect(page.getByText('The trash is empty')).toBeVisible()
})

test('open a file from the link an agent gives', async ({ page, request }) => {
  const headers = { Authorization: `Bearer ${homecloud('create-agent', 'Grapher').trim()}` }
  const picture = Buffer.from(
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
    'base64',
  )
  const started = await request.post('/api/agent/uploads', {
    headers,
    data: { name: 'graph.png', size: picture.length, content_type: 'image/png' },
  })
  const upload = await started.json()
  await request.put(upload.url, {
    headers: { 'Content-Type': upload.content_type, 'If-None-Match': '*' },
    data: picture,
  })
  const finished = await request.post(`/api/agent/uploads/${upload.id}/finish`, { headers })
  const { url } = await finished.json()

  await enrol(page)
  await page.context().clearCookies()
  await page.goto(url)
  await page.getByRole('button', { name: 'Log in with a passkey' }).click()
  await expect(page.getByRole('heading', { name: 'graph.png' })).toBeVisible()
  const preview = page.getByRole('img', { name: 'graph.png' })
  await expect.poll(() => preview.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBe(1)

  const downloading = page.waitForEvent('download')
  await page.getByRole('link', { name: 'Download' }).click()
  expect((await downloading).suggestedFilename()).toBe('graph.png')

  await page.getByRole('button', { name: 'Create link' }).click()
  await expect(page.getByLabel('Link to graph.png')).toBeVisible()

  await page.getByLabel('Name').fill('December.png')
  await page.getByRole('button', { name: 'Save changes' }).click()
  await expect(page.getByRole('heading', { name: 'December.png' })).toBeVisible()

  await page.getByRole('button', { name: 'Move to trash' }).click()
  await expect(page.getByText('Moved December.png to the trash')).toBeVisible()
  await page.goto(url)
  await expect(page.getByText('This file is in the trash.')).toBeVisible()
})

test('show a web page without letting it into the app', async ({ page }) => {
  const contents = `<h1>Café report</h1><p></p>
    <script>
      let app = 'open'
      try { parent.document.title } catch { app = 'closed' }
      document.querySelector('p').textContent = 'origin ' + origin + ', app ' + app
    </script>`
  await enrol(page)
  await upload(page, { ...file('report.html', contents), mimeType: 'text/html' })
  await expect(row(page, 'report.html')).toBeVisible()
  const { files } = await (await page.request.get('/api/files')).json()
  const { id } = files.find(({ name }: { name: string }) => name === 'report.html')

  await page.goto(`/files/${id}`)
  const shown = page.frameLocator('iframe')
  await expect(shown.getByRole('heading', { name: 'Café report' })).toBeVisible()
  await expect(shown.getByRole('paragraph')).toHaveText('origin null, app closed')

  const opening = page.waitForEvent('popup')
  await page.getByRole('link', { name: 'Open the page in a new tab' }).click()
  const tab = await opening
  await expect(tab.getByRole('heading', { name: 'Café report' })).toBeVisible()
  // Alone in a tab, the page is its own parent, but still not the app's origin.
  await expect(tab.getByRole('paragraph')).toHaveText('origin null, app open')
})

test('swap pastes with an agent', async ({ page, request }) => {
  const headers = { Authorization: `Bearer ${homecloud('create-agent', 'Reader').trim()}` }
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await enrol(page)
  await page.getByRole('link', { name: 'Pastes' }).click()
  await expect(page.getByText('No pastes yet')).toBeVisible()
  const save = async (text: string) => {
    await page.getByLabel('Text to save').fill(text)
    await page.getByRole('button', { name: 'Save paste' }).click()
    await expect(page.getByLabel('Text to save')).toHaveValue('')
  }
  const text = 'Plan for <b>tomorrow</b>\n\n  - café'
  await save(text)
  await save('Something newer')
  await expect(page.getByRole('main').getByRole('listitem').first()).toContainText(
    'Something newer.txt',
  )

  const paste = row(page, 'Plan for')
  await paste.getByRole('button', { name: 'Copy link' }).click()
  await expect(paste.getByRole('button', { name: 'Copied' })).toBeVisible()
  const link = await page.evaluate(() => navigator.clipboard.readText())
  const id = link.split('/').at(-1)
  const read = await request.get(`/api/agent/pastes/${id}`, { headers })
  expect(read.headers()['content-type']).toBe('text/plain; charset=utf-8')
  expect(await read.text()).toBe(text)

  await page.goto(link)
  await expect(page.locator('pre')).toHaveText(text, { useInnerText: true })
  await page.getByRole('button', { name: 'Copy text' }).click()
  await expect(page.getByRole('button', { name: 'Copied' })).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(text)

  const reply = 'Looks good'
  const started = await request.post('/api/agent/pastes', {
    headers,
    data: { name: 'Reply.txt', size: reply.length },
  })
  const upload = await started.json()
  await request.put(upload.url, {
    headers: { 'Content-Type': upload.content_type, 'If-None-Match': '*' },
    data: Buffer.from(reply),
  })
  const finished = await request.post(`/api/agent/uploads/${upload.id}/finish`, { headers })
  await page.goto('/pastes')
  await expect(row(page, 'Reply.txt')).toContainText('Reader')
  await page.goto((await finished.json()).url)
  await expect(page.locator('pre')).toHaveText(reply)
  await expect(page.getByText('added by Reader')).toBeVisible()

  await page.goto(link)
  await page.getByRole('button', { name: 'Move to trash' }).click()
  await expect(page.getByText(/^Moved Plan for/)).toBeVisible()
  expect((await request.get(`/api/agent/pastes/${id}`, { headers })).status()).toBe(404)
})

test('approve a file an agent asks to share', async ({ page, request }) => {
  const token = homecloud('create-agent', 'Billy').trim()
  const headers = { Authorization: `Bearer ${token}` }
  const ask = async (name: string) => {
    const started = await request.post('/api/agent/uploads', {
      headers,
      data: { name, size: 5, content_type: 'text/plain' },
    })
    const upload = await started.json()
    const stored = await request.put(upload.url, {
      headers: { 'Content-Type': upload.content_type, 'If-None-Match': '*' },
      data: Buffer.from('hello'),
    })
    expect(stored.ok()).toBe(true)
    await request.post(`/api/agent/uploads/${upload.id}/finish`, { headers })
    const asked = await request.post(`/api/agent/files/${upload.id}/requests`, {
      headers,
      data: { seconds: 2 * 24 * 60 * 60, reason: 'You wanted a graph', title: 'A graph' },
    })
    return (await asked.json()) as { id: string; approve_url: string; public_url?: string }
  }
  const status = async (id: string) =>
    (await request.get(`/api/agent/requests/${id}`, { headers })).json()

  await enrol(page)
  // The link has to survive logging in on the way.
  await page.context().clearCookies()
  const graph = await ask('graph.txt')
  expect(graph.public_url).toBeUndefined()
  await page.goto(graph.approve_url)
  await page.getByRole('button', { name: 'Log in with a passkey' }).click()
  await expect(page.getByRole('heading', { name: 'Share this file?' })).toBeVisible()
  await expect(page.getByText('You wanted a graph')).toBeVisible()
  await expect(page.getByLabel('Link lasts').locator('option:checked')).toHaveText('2 days')
  await expect(page.getByLabel('Title shown in chats')).toHaveValue('A graph')
  await page.getByLabel('Title shown in chats').fill('Electricity in December')
  await page.getByRole('button', { name: 'Approve' }).click()
  await expect(page.getByText('Electricity in December')).toBeVisible()
  const link = await page.getByLabel('Link to graph.txt').inputValue()
  expect(await status(graph.id)).toMatchObject({ status: 'approved', public_url: link })

  const unwanted = await ask('unwanted.txt')
  await page.getByRole('link', { name: 'Links' }).click()
  await page.getByRole('link', { name: /unwanted\.txt/ }).click()
  await page.getByRole('button', { name: 'Dismiss' }).click()
  await expect(page.getByText('Nothing was shared')).toBeVisible()
  expect(await status(unwanted.id)).toMatchObject({ status: 'dismissed' })

  await page.goto('/links/history')
  await expect(row(page, "You dismissed Billy's request")).toContainText('unwanted.txt')
  await expect(row(page, "You approved Billy's request")).toContainText(link)

  await page.getByRole('link', { name: 'Settings' }).click()
  await row(page, 'Billy').getByRole('button', { name: 'Remove' }).click()
  await expect(row(page, 'Billy')).toHaveCount(0)
  expect((await request.get('/api/agent/requests', { headers })).status()).toBe(401)
})

/** Enough of a PDF for a browser to open its viewer. */
const pdf = Buffer.from(`%PDF-1.4
1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj
2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj
3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 300 200]/Contents 4 0 R/Resources<</Font<</F1<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>>>>>>>endobj
4 0 obj<</Length 48>>stream
BT /F1 18 Tf 40 100 Td (November statement) Tj ET
endstream endobj
trailer<</Root 1 0 R>>`)

test('send files from a phone and sort them', async ({ page, request }) => {
  await enrol(page)
  await page.getByRole('link', { name: 'Inbox' }).click()
  await expect(page.getByText('Nothing to sort')).toBeVisible()
  await page.getByRole('link', { name: 'Set up a phone' }).click()
  await page.getByRole('button', { name: 'Add iPhone' }).click()
  await page.getByLabel('Name').fill('Test phone')
  await page.getByRole('button', { name: 'Continue' }).click()
  const address = await page.getByLabel('Address').inputValue()
  const headers = { Authorization: await page.getByLabel('Authorization').inputValue() }
  await page.getByRole('button', { name: 'Close' }).click()

  const send = (name: string, mimeType: string, buffer: Buffer) =>
    request.post(address, { headers, multipart: { file: { name, mimeType, buffer } } })
  const sent = await send('document(3).pdf', 'application/octet-stream', pdf)
  expect(await sent.text()).toBe('Added to Inbox: document(3).pdf')
  await send('letter.txt', 'text/plain', Buffer.from('Dear Edward'))
  await send('junk.txt', 'text/plain', Buffer.from('buy now'))

  await page.goto('/inbox')
  await expect(page.getByRole('navigation', { name: 'Main' })).toContainText('Inbox3')
  const viewed = page.waitForResponse(
    (response) => response.headers()['content-type'] === 'application/pdf',
  )
  await page.getByRole('link', { name: 'Sort files' }).click()
  expect((await viewed).headers()['content-disposition']).toContain('inline')
  await expect(page.getByRole('heading', { name: 'document(3).pdf' })).toBeVisible()
  await page.getByLabel('Name').fill('2026-11 Statement.pdf')
  await page.getByLabel('Folder', { exact: true }).fill('Finance/Statements')
  await page.getByRole('button', { name: 'File and next' }).click()

  await expect(page.getByRole('heading', { name: 'letter.txt' })).toBeVisible()
  await expect(page.getByLabel('Name')).toHaveValue('letter.txt')
  await expect(page.locator('pre')).toHaveText('Dear Edward')
  await page.getByRole('button', { name: 'Finance/Statements' }).click()
  await page.getByRole('button', { name: 'File and next' }).click()

  await expect(page.getByRole('heading', { name: 'junk.txt' })).toBeVisible()
  await page.getByRole('button', { name: 'Trash' }).click()
  await expect(page.getByText('Nothing to sort')).toBeVisible()
  await page.goto('/?folder=Finance/Statements')
  await expect(row(page, '2026-11 Statement.pdf')).toBeVisible()
  await expect(row(page, 'letter.txt')).toBeVisible()

  await page.getByRole('link', { name: 'Settings' }).click()
  await row(page, 'Test phone').getByRole('button', { name: 'Remove' }).click()
  await expect(row(page, 'Test phone')).toHaveCount(0)
  expect((await send('late.txt', 'text/plain', Buffer.from('x'))).status()).toBe(401)
})

test('move several files at once', async ({ page }) => {
  await enrol(page)
  await page.goto('/?folder=Unsorted')
  await upload(page, file('one.txt', '1'), file('two.txt', '2'), file('three.txt', '3'))
  await expect(row(page, 'three.txt')).toBeVisible()
  await page.getByRole('button', { name: 'Select' }).click()
  await page.getByRole('main').getByRole('button', { name: /^one/ }).click()
  await page.getByRole('main').getByRole('button', { name: /^two/ }).click()
  await expect(page.getByText('2 selected')).toBeVisible()
  await page.getByRole('button', { name: 'Move' }).click()
  await page.getByRole('combobox', { name: 'Folder' }).fill('Sorted')
  await page.getByRole('dialog').getByRole('button', { name: 'Move' }).click()
  await expect(page.getByText('Moved 2 files to Sorted')).toBeVisible()
  await expect(row(page, 'one.txt')).toHaveCount(0)
  await expect(row(page, 'three.txt')).toBeVisible()
  await page.goto('/?folder=Sorted')
  await expect(row(page, 'one.txt')).toBeVisible()
  await expect(row(page, 'two.txt')).toBeVisible()
})

test('upload a folder, then again after changing it', async ({ page }, testInfo) => {
  const folder = join(testInfo.outputDir, 'Finance')
  const write = (path: string, contents: string) => {
    mkdirSync(dirname(join(folder, path)), { recursive: true })
    writeFileSync(join(folder, path), contents)
    const changed = new Date('2019-05-03T10:00:00Z')
    utimesSync(join(folder, path), changed, changed)
  }
  write('Payslips/2019-04.txt', 'April')
  write('Payslips/2019-05.txt', 'May')
  write('Tax/2018-19/P60.txt', 'tax')
  write('scan.bin', 'x'.repeat(1_000_001))
  write('.DS_Store', 'junk')

  await enrol(page)
  await page.goto('/?folder=Archive')
  const uploads = page.getByRole('region', { name: 'Uploads' })
  const send = () => page.getByLabel('Choose a folder to upload').setInputFiles(folder)
  await send()
  await expect(uploads).toContainText('3 uploaded, 1 not uploaded, 1 system file left out')
  await expect(uploads).toContainText('Too big. Files can be up to 1.0 MB.')
  await uploads.getByRole('button', { name: 'Clear' }).click()

  rmSync(join(folder, 'scan.bin'))
  writeFileSync(join(folder, 'Payslips/2019-05.txt'), 'May, corrected')
  await send()
  await expect(uploads).toContainText('0 uploaded, 2 already there, 1 not uploaded')
  await expect(uploads).toContainText('already in Archive/Finance/Payslips')
  await uploads.getByRole('button', { name: 'Replace' }).click()
  await expect(uploads).toContainText('1 uploaded, 2 already there')

  await page.goto('/?folder=Archive/Finance/Payslips')
  await expect(page.getByRole('main').getByRole('listitem')).toHaveCount(2)
  await page
    .getByRole('main')
    .getByRole('button', { name: /^2019-04/ })
    .click()
  await expect(page.getByRole('dialog')).toContainText('last changed 3 May 2019')
  await page.goto('/?folder=Archive/Finance/Tax/2018-19')
  await expect(row(page, 'P60.txt')).toBeVisible()
})

test('drop a folder', async ({ page }) => {
  await enrol(page)
  // Browsers only give a real folder to a real drop, so this stands in for one.
  await page.locator('.drop-area').evaluate((area) => {
    const file = (name: string) => ({
      name,
      isDirectory: false,
      file: (done: (file: File) => void) => done(new File([name], name)),
    })
    const folder = (name: string, batches: unknown[][]) => ({
      name,
      isDirectory: true,
      createReader: () => ({
        readEntries: (done: (some: unknown[]) => void) => done(batches.shift() ?? []),
      }),
    })
    const entry = folder('Letters', [
      [file('a.txt')],
      [file('b.txt'), folder('Old', [[file('c.txt')]])],
    ])
    const event = new Event('drop', { bubbles: true, cancelable: true })
    Object.assign(event, {
      dataTransfer: {
        items: [{ kind: 'file', webkitGetAsEntry: () => entry, getAsFile: () => null }],
      },
    })
    area.dispatchEvent(event)
  })
  await expect(page.getByRole('region', { name: 'Uploads' })).toContainText('3 uploaded')
  await page.goto('/?folder=Letters')
  await expect(row(page, 'b.txt')).toBeVisible()
  await expect(page.getByRole('link', { name: /Old/ })).toBeVisible()
})

test('an agent looks, asks and reads what it is allowed to', async ({ page, request }) => {
  const headers = { Authorization: `Bearer ${homecloud('create-agent', 'Clerk').trim()}` }
  type Listed = { id: string; folder: string; name: string }
  const list = async (query = ''): Promise<Listed[]> =>
    (await request.get(`/api/agent/files?folder=Pay&q=${query}`, { headers })).json()

  await enrol(page)
  await page.goto('/?folder=Pay/Slips')
  await upload(page, file('2026-10.txt', 'October'), file('2026-11.txt', 'November'))
  await expect(row(page, '2026-11.txt')).toBeVisible()
  await page.goto('/?folder=Pay/Private')
  await upload(page, file('diary.txt', 'secret'))
  await expect(row(page, 'diary.txt')).toBeVisible()
  expect((await list()).map(({ name }) => name)).toEqual([
    'diary.txt',
    '2026-10.txt',
    '2026-11.txt',
  ])
  await page.getByRole('button', { name: 'Rename or delete folder' }).click()
  await page.getByRole('button', { name: 'Hide from agents' }).click()
  await expect(page.getByRole('button', { name: 'Stop hiding from agents' })).toBeVisible()
  const files = await list()
  expect(files.map(({ name }) => name)).toEqual(['2026-10.txt', '2026-11.txt'])

  const asked = await request.post('/api/agent/reads', {
    headers,
    data: { file_ids: files.map(({ id }) => id), seconds: 86400, reason: 'To add up your pay' },
  })
  const { id, approve_url } = await asked.json()
  const get = (file: Listed) => request.get(`/api/agent/reads/${id}/files/${file.id}`, { headers })
  expect((await get(files[0]!)).status()).toBe(404)

  await page.goto('/')
  await expect(page.getByRole('navigation', { name: 'Main' })).toContainText('Settings1')
  await page.goto(approve_url)
  await expect(page.getByRole('heading', { name: 'Let Clerk read these files?' })).toBeVisible()
  await expect(page.getByText('To add up your pay')).toBeVisible()
  await page.getByRole('checkbox', { name: /2026-10/ }).uncheck()
  await page.getByRole('button', { name: 'Allow 1 file' }).click()
  await expect(page.getByText('Clerk can read the ticked files until')).toBeVisible()
  expect((await get(files[0]!)).status()).toBe(404)
  const contents = await (await get(files[1]!)).json()
  expect(await (await request.get(contents.url)).text()).toBe('November')

  await page.goto('/agents')
  await expect(row(page, 'Pay/Private')).toBeVisible()
  await row(page, 'Clerk: 1 file').getByRole('button', { name: 'Stop' }).click()
  await expect(row(page, 'Clerk: 1 file')).toHaveCount(0)
  expect((await get(files[1]!)).status()).toBe(404)
  await page.getByRole('link', { name: 'History' }).click()
  await expect(row(page, 'Clerk read a file')).toContainText('Pay/Slips/2026-11.txt')
  await expect(row(page, 'You stopped Clerk reading 1 file')).toBeVisible()
})

test('use the place an agent suggests', async ({ page, request }) => {
  const headers = { Authorization: `Bearer ${homecloud('create-agent', 'Filer').trim()}` }
  await enrol(page)
  await page.goto('/inbox')
  await upload(page, file('document(7).txt', 'P60'))
  await expect(row(page, 'document(7).txt')).toBeVisible()
  const listed = await (await request.get('/api/agent/files?folder=Inbox', { headers })).json()
  const suggested = await request.put(`/api/agent/files/${listed[0].id}/suggestion`, {
    headers,
    data: { folder: 'Finance/Tax/2025-26', name: 'P60.txt' },
  })
  expect(suggested.status()).toBe(204)
  await page.reload()
  await expect(row(page, 'document(7).txt')).toContainText(
    'Filer suggests Finance/Tax/2025-26/P60.txt',
  )
  await page.getByRole('link', { name: 'Sort files' }).click()
  await page.getByRole('button', { name: 'Use this' }).click()
  await expect(page.getByLabel('Name')).toHaveValue('P60.txt')
  await page.getByRole('button', { name: 'File it' }).click()
  await expect(page.getByText('Nothing to sort')).toBeVisible()
  await page.goto('/?folder=Finance/Tax/2025-26')
  await expect(row(page, 'P60.txt')).toBeVisible()
})
