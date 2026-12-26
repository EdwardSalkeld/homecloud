/** A file to upload, with the folder path it had inside what was chosen. */
export type Picked = { file: File; path: string }

// Made by the system or by Dropbox and Office, and of no use here.
const JUNK = /^(\.DS_Store|\._.*|Icon\r|Thumbs\.db|desktop\.ini|\.dropbox(\.attr)?|~\$.*)$/i
const JUNK_FOLDER = /(^|\/)(\.dropbox\.cache|__MACOSX)(\/|$)/i

export const isJunk = ({ file, path }: Picked) => JUNK.test(file.name) || JUNK_FOLDER.test(path)

/** Files from a folder picker, which gives each a path such as "Finance/2025/a.pdf". */
export const fromPicker = (files: Iterable<File>): Picked[] =>
  [...files].map((file) => ({
    file,
    path: file.webkitRelativePath.split('/').slice(0, -1).join('/'),
  }))

/** Files from a drop, including those inside any folders. */
export async function fromDrop(items: DataTransferItemList): Promise<Picked[]> {
  // The list is emptied once the event has been handled, so read it first.
  const dropped = [...items]
    .filter((item) => item.kind === 'file')
    .map((item) => ({ entry: item.webkitGetAsEntry(), file: item.getAsFile() }))
  const found = await Promise.all(
    dropped.map(({ entry, file }) =>
      entry?.isDirectory
        ? walk(entry as FileSystemDirectoryEntry, entry.name)
        : file
          ? [{ file, path: '' }]
          : [],
    ),
  )
  return found.flat()
}

async function walk(folder: FileSystemDirectoryEntry, path: string): Promise<Picked[]> {
  const reader = folder.createReader()
  const found: Picked[] = []
  for (;;) {
    // Gives some of the entries each time, and none at the end.
    const entries = await new Promise<FileSystemEntry[]>((resolve, reject) =>
      reader.readEntries(resolve, reject),
    )
    if (!entries.length) return found
    for (const entry of entries) {
      if (entry.isDirectory) {
        found.push(...(await walk(entry as FileSystemDirectoryEntry, `${path}/${entry.name}`)))
      } else {
        const file = await new Promise<File>((resolve, reject) =>
          (entry as FileSystemFileEntry).file(resolve, reject),
        )
        found.push({ file, path })
      }
    }
  }
}
