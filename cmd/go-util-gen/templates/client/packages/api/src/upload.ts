// Direct PUT to a presigned object-storage URL. Kept in @workspace/api so apps
// still have a single integration layer and never construct their own requests.

export type PutObjectOptions = {
  url: string
  file: Blob
  contentType: string
  headers?: Record<string, string>
  onProgress?: (percent: number) => void
}

export function putObject({
  url,
  file,
  contentType,
  headers,
  onProgress,
}: PutObjectOptions): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open("PUT", url)

    for (const [name, value] of Object.entries(headers ?? {})) {
      const header = name.toLowerCase()
      // Browsers forbid setting these; the signature already covers the real
      // host and content type, so the request still validates.
      if (header === "content-type" || header === "host" || header === "content-length") {
        continue
      }
      xhr.setRequestHeader(name, value)
    }
    xhr.setRequestHeader("Content-Type", contentType)

    xhr.upload.onprogress = (event) => {
      if (event.lengthComputable && event.total > 0) {
        onProgress?.(Math.round((event.loaded / event.total) * 100))
      }
    }
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) resolve()
      else reject(new Error(`Upload failed with status ${xhr.status}`))
    }
    xhr.onerror = () => reject(new Error("Upload failed (network error)"))
    xhr.send(file)
  })
}
