import { z } from "zod"

// E.164-style values produced by @workspace/ui/components/phone-input.
export const phoneSchema = z
  .string()
  .trim()
  .refine((value) => value === "" || /^\+[1-9]\d{6,14}$/.test(value), {
    message: "Enter a valid phone number with country code",
  })

export const createUserSchema = z.object({
  email: z.email("Enter a valid email address"),
  name: z.string().trim().min(1, "Name is required"),
  phone: phoneSchema.optional(),
  password: z.string().min(8, "Use at least 8 characters"),
})

export const updateUserSchema = z.object({
  name: z.string().trim().min(1, "Name is required"),
  phone: phoneSchema.optional(),
})

export const createRoleSchema = z.object({
  name: z.string().trim().min(1, "Role name is required"),
  permissions: z.array(z.string().min(1)),
  type: z.enum(["system", "user", "api"]).default("user"),
  description: z.string().trim().optional(),
})

export const rolePermissionsSchema = z.object({
  permissions: z.array(z.string().min(1)).min(1, "Select at least one permission"),
})

export const userRolesSchema = z.object({
  roleIds: z.array(z.number().int().positive()),
})

export type CreateUserInput = z.infer<typeof createUserSchema>
export type UpdateUserInput = z.infer<typeof updateUserSchema>
export type CreateRoleInput = z.infer<typeof createRoleSchema>
export type RolePermissionsInput = z.infer<typeof rolePermissionsSchema>
export type UserRolesInput = z.infer<typeof userRolesSchema>
