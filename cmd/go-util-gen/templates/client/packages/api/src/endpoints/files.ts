import { api, idempotencyHeaders } from "../api"

export type UploadRequest = {
  fileName: string
  mimeType: string
  folder?: string
  checksum?: string
  idempotencyKey: string
}

export type UploadTicket = {
  uploadUrl: string
  key: string
  fileId: string
  headers?: Record<string, string>
}

export type UploadResponse = { data?: UploadTicket }

export type StoredFile = {
  id: string
  originalName?: string
  mimeType?: string
  size?: number
  url?: string
  key?: string
  status?: string
  checksum?: string
  checksumVerified?: boolean
  createdAt?: string
}


export type Attachment = {
  id: string
  entityType: string
  entityId: string
  fileId: string
  kind?: string
  file?: StoredFile
  createdAt: string
}

export type AttachmentList = { data?: Attachment[] }
export type AttachFileInput = {
  entityType: string
  entityId: string
  fileId: string
  kind?: string
}

export type FileListResponse = {
  data?: StoredFile[]
  meta?: { page?: number; limit?: number; total?: number; totalPages?: number }
}

export type MyFilesResponse = { data?: StoredFile[] }
export type FileResponse = { data?: StoredFile }
export type DownloadUrlResponse = { data?: { downloadUrl: string } }

export const fileEndpoints = api.injectEndpoints({
  endpoints: (builder) => ({
    requestUpload: builder.mutation<UploadResponse, UploadRequest>({
      query: ({ idempotencyKey, ...body }) => ({
        url: "/files/upload-url", method: "POST", body,
        headers: idempotencyHeaders(idempotencyKey),
      }),
      invalidatesTags: ["Audit"],
    }),
    confirmUpload: builder.mutation<unknown, { fileId: string; key: string; idempotencyKey: string }>({
      query: ({ idempotencyKey, ...body }) => ({
        url: "/files/confirm", method: "POST", body,
        headers: idempotencyHeaders(idempotencyKey),
      }),
      invalidatesTags: ["File", "Audit"],
    }),

    listAttachments: builder.query<AttachmentList, { entityType: string; entityId: string }>({
      query: ({ entityType, entityId }) => ({
        url: "/files/attachments",
        params: { entityType, entityId },
      }),
      providesTags: ["File"],
    }),
    attachFile: builder.mutation<{ data?: Attachment }, AttachFileInput>({
      query: (body) => ({ url: "/files/attachments", method: "POST", body }),
      invalidatesTags: ["File", "Audit"],
    }),
    detachFile: builder.mutation<unknown, string>({
      query: (id) => ({ url: `/files/attachments/${id}`, method: "DELETE" }),
      invalidatesTags: ["File", "Audit"],
    }),
    getFiles: builder.query<FileListResponse, { page?: number; limit?: number } | void>({
      query: (args) => ({ url: "/files", params: args ?? undefined }),
      providesTags: ["File"],
    }),
    getMyFiles: builder.query<MyFilesResponse, void>({
      query: () => "/files/mine",
      providesTags: ["File"],
    }),
    verifyFile: builder.query<{ data?: { valid: boolean; checksum: string } }, string>({
      query: (id) => `/files/${id}/verify`,
    }),
    getFile: builder.query<FileResponse, string>({
      query: (id) => `/files/${id}`,
      providesTags: ["File"],
    }),
    getDownloadUrl: builder.query<DownloadUrlResponse, string>({
      query: (id) => `/files/${id}/download`,
      providesTags: ["File"],
    }),
    deleteFile: builder.mutation<unknown, string>({
      query: (id) => ({ url: `/files/${id}`, method: "DELETE" }),
      invalidatesTags: ["File", "Audit"],
    }),
  }),
})

export const {
  useListAttachmentsQuery,
  useAttachFileMutation,
  useDetachFileMutation,
  useRequestUploadMutation,
  useConfirmUploadMutation,
  useGetFilesQuery,
  useGetMyFilesQuery,
  useGetFileQuery,
  useGetDownloadUrlQuery,
  useVerifyFileQuery,
  useLazyVerifyFileQuery,
  useLazyGetDownloadUrlQuery,
  useDeleteFileMutation,
} = fileEndpoints
