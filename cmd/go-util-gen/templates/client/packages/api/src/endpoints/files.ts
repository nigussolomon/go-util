import { api } from "../api"

export type UploadRequest = {
  fileName: string
  mimeType: string
  folder?: string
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
  createdAt?: string
}

export type FileListResponse = {
  data?: { data?: StoredFile[]; meta?: Record<string, unknown> }
}

export const fileEndpoints = api.injectEndpoints({
  endpoints: (builder) => ({
    requestUpload: builder.mutation<UploadResponse, UploadRequest>({
      query: (body) => ({ url: "/files/upload-url", method: "POST", body }),
    }),
    confirmUpload: builder.mutation<unknown, { fileId: string; key: string }>({
      query: (body) => ({ url: "/files/confirm", method: "POST", body }),
      invalidatesTags: ["File", "Audit"],
    }),
    getFiles: builder.query<FileListResponse, { page?: number; limit?: number } | void>({
      query: (args) => ({ url: "/files", params: args ?? undefined }),
      providesTags: ["File"],
    }),
    deleteFile: builder.mutation<unknown, string>({
      query: (id) => ({ url: `/files/${id}`, method: "DELETE" }),
      invalidatesTags: ["File", "Audit"],
    }),
  }),
})

export const {
  useRequestUploadMutation,
  useConfirmUploadMutation,
  useGetFilesQuery,
  useDeleteFileMutation,
} = fileEndpoints
