import { api } from "../api"
export type LoginRequest = { email: string; password: string }
export type RegisterRequest = { email: string; password: string; name?: string; telegramLinkToken?: string }
export type VerifyRequest = { email: string; code: string }
export type MeResponse = {
  data?: { id?: string; email?: string; name?: string; phone?: string }
}
export type PermissionsResponse = { data?: string[] }
export type PasswordResetRequest = { email: string }
export type PasswordResetConfirm = { token: string; newPassword: string }
export type OtpLoginRequest = { identifier: string; otpCode: string }
export type AuthConfig = {
  data?: { otpChannel: string; otpEnabled: boolean; googleEnabled: boolean; telegramEnabled: boolean }
}
export type OAuthConnection = { provider: string; email: string }
export type OAuthConnectionList = { data?: OAuthConnection[] }
export type MfaStatus = { data?: { enabled: boolean; questions: string[] } }
export type SecurityQuestion = { key: string; prompt: string }
export type SecurityQuestionList = { data?: SecurityQuestion[] }
export type SecurityAnswerInput = { questionKey: string; answer: string }
export type MfaRecoverRequest = { email: string; questionKey: string; answer: string }
export type TelegramInitDataRequest = { botId?: string; initData: string }
export type TelegramVerifyResponse = {
  data?: {
    linkToken: string
    identity: { botId: string; telegramUserId: string; username?: string; firstName?: string; lastName?: string }
  }
}
export type TelegramLoginResponse = {
  data?: {
    needsRegistration?: boolean
    linkToken?: string
    identity?: { botId: string; telegramUserId: string; username?: string; firstName?: string; lastName?: string }
    accessToken?: string
  }
}

export const authEndpoints = api.injectEndpoints({
  endpoints: (builder) => ({
    telegramVerify: builder.mutation<TelegramVerifyResponse, TelegramInitDataRequest>({
      query: (body) => ({ url: "/auth/telegram/verify", method: "POST", body }),
      invalidatesTags: ["Audit"],
    }),
    telegramLogin: builder.mutation<TelegramLoginResponse, TelegramInitDataRequest>({
      query: (body) => ({ url: "/auth/telegram/login", method: "POST", body }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    telegramLink: builder.mutation<unknown, TelegramInitDataRequest>({
      query: (body) => ({ url: "/auth/telegram/link", method: "POST", body }),
      invalidatesTags: ["User", "Audit"],
    }),
    login: builder.mutation<unknown, LoginRequest>({
      query: (body) => ({ url: "/auth/login", method: "POST", body }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    register: builder.mutation<unknown, RegisterRequest>({
      query: (body) => ({ url: "/auth/register", method: "POST", body }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    verify: builder.mutation<unknown, VerifyRequest>({
      query: (body) => ({ url: "/auth/verify", method: "POST", body }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    logout: builder.mutation<unknown, void>({
      query: () => ({ url: "/auth/logout", method: "POST" }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    getAuthConfig: builder.query<AuthConfig, void>({
      query: () => "/auth/config",
    }),
    getOAuthConnections: builder.query<OAuthConnectionList, void>({
      query: () => "/auth/oauth/connections",
      providesTags: ["User"],
    }),
    unlinkOAuth: builder.mutation<unknown, string>({
      query: (provider) => ({
        url: `/auth/oauth/connections/${provider}`,
        method: "DELETE",
      }),
      invalidatesTags: ["User", "Audit"],
    }),
    requestOtp: builder.mutation<unknown, { identifier: string }>({
      query: (body) => ({ url: "/auth/otp/request", method: "POST", body }),
      invalidatesTags: ["Audit"],
    }),
    loginWithOtp: builder.mutation<unknown, OtpLoginRequest>({
      query: (body) => ({ url: "/auth/otp/login", method: "POST", body }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    getMfaStatus: builder.query<MfaStatus, void>({
      query: () => "/auth/mfa",
      providesTags: ["User"],
    }),
    enableMfa: builder.mutation<MfaStatus, { otpCode: string }>({
      query: (body) => ({ url: "/auth/mfa/enable", method: "POST", body }),
      invalidatesTags: ["User", "Audit"],
    }),
    disableMfa: builder.mutation<MfaStatus, { otpCode: string }>({
      query: (body) => ({ url: "/auth/mfa/disable", method: "POST", body }),
      invalidatesTags: ["User", "Audit"],
    }),
    getSecurityQuestions: builder.query<SecurityQuestionList, void>({
      query: () => "/auth/security-questions",
    }),
    saveSecurityQuestions: builder.mutation<MfaStatus, { answers: SecurityAnswerInput[] }>({
      query: (body) => ({ url: "/auth/security-questions", method: "POST", body }),
      invalidatesTags: ["User", "Audit"],
    }),
    recoverMfa: builder.mutation<unknown, MfaRecoverRequest>({
      query: (body) => ({ url: "/auth/mfa/recover", method: "POST", body }),
      invalidatesTags: ["User", "Audit"],
    }),
    requestPasswordReset: builder.mutation<unknown, PasswordResetRequest>({
      query: (body) => ({ url: "/auth/password-reset/request", method: "POST", body }),
      invalidatesTags: ["Audit"],
    }),
    resetPassword: builder.mutation<unknown, PasswordResetConfirm>({
      query: (body) => ({ url: "/auth/password-reset/reset", method: "POST", body }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    getMe: builder.query<MeResponse, void>({
      query: () => "/auth/me",
      providesTags: ["Auth"],
    }),
    getPermissions: builder.query<PermissionsResponse, void>({
      query: () => "/auth/me/permissions",
      providesTags: ["Auth"],
    }),
    resendVerification: builder.mutation<unknown, { identifier?: string; email?: string }>({
      query: (body) => ({ url: "/auth/verify/resend", method: "POST", body }),
    }),
    getMySessions: builder.query<{ data?: Array<{ id: number; userAgent?: string; ip?: string; createdAt?: string; lastUsedAt?: string }> }, void>({
      query: () => "/auth/me/sessions",
      providesTags: ["Auth"],
    }),
    revokeMySession: builder.mutation<unknown, number | string>({
      query: (sessionId) => ({ url: `/auth/me/sessions/${sessionId}`, method: "DELETE" }),
      invalidatesTags: ["Auth"],
    }),
  }),
})

export const {
  useTelegramVerifyMutation,
  useTelegramLoginMutation,
  useTelegramLinkMutation,
  useLoginMutation,
  useRegisterMutation,
  useVerifyMutation,
  useLogoutMutation,
  useGetMeQuery,
  useGetPermissionsQuery,
  useResendVerificationMutation,
  useGetMySessionsQuery,
  useRevokeMySessionMutation,
  useGetAuthConfigQuery,
  useGetOAuthConnectionsQuery,
  useUnlinkOAuthMutation,
  useRequestOtpMutation,
  useLoginWithOtpMutation,
  useGetMfaStatusQuery,
  useEnableMfaMutation,
  useDisableMfaMutation,
  useGetSecurityQuestionsQuery,
  useSaveSecurityQuestionsMutation,
  useRecoverMfaMutation,
  useRequestPasswordResetMutation,
  useResetPasswordMutation,
} = authEndpoints
