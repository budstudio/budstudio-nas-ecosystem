import { z } from "zod";

export const loginSchema = z.object({
  username: z
    .string()
    .trim()
    .min(1, "Informe o usuário.")
    .max(64, "Usuário muito longo (máximo 64 caracteres)."),
  password: z
    .string()
    .min(1, "Informe a senha.")
    .max(1024, "Senha muito longa."),
});

export type LoginForm = z.infer<typeof loginSchema>;

export const createLinkSchema = z.object({
  path: z
    .string()
    .trim()
    .min(1, "Informe o caminho de um arquivo ou diretório dentro das raízes permitidas."),
  label: z
    .string()
    .trim()
    .max(120, "Rótulo muito longo (máximo 120 caracteres)."),
  ttl: z
    .string()
    .trim()
    .refine((value) => {
      const parsed = Number(value);
      return Number.isInteger(parsed) && parsed > 0 && parsed <= 43_800;
    }, "Validade inválida."),
});

export type CreateLinkForm = z.infer<typeof createLinkSchema>;

export const bwLimitSchema = z
  .string()
  .trim()
  .refine(
    (value) =>
      value === "" ||
      (/^\d+$/.test(value) && Number(value) >= 0 && Number(value) <= 1_000_000),
    "Limite de banda deve ser um inteiro entre 0 e 1.000.000 KiB/s (0 = ilimitado).",
  )
  .transform((value) => (value === "" ? 0 : Number(value)));

export const transferSchema = z.object({
  source: z.string().trim().min(1, "Informe origem e diretório de destino."),
  dest_dir: z.string().trim().min(1, "Informe origem e diretório de destino."),
  name: z
    .string()
    .trim()
    .max(255, "Nome muito longo (máximo 255 caracteres)."),
  bwlimit: bwLimitSchema,
});

export type TransferForm = z.infer<typeof transferSchema>;

export const syncSchema = z.object({
  remote: z.string().trim().min(1, "Selecione um remote rclone configurado."),
  source: z
    .string()
    .trim()
    .min(1, "Informe a origem no remote e o diretório local de destino."),
  dest_dir: z
    .string()
    .trim()
    .min(1, "Informe a origem no remote e o diretório local de destino."),
  bwlimit: bwLimitSchema,
});

export type SyncForm = z.infer<typeof syncSchema>;

export const brandingSchema = z.object({
  name: z
    .string()
    .trim()
    .min(1, "O nome do branding é obrigatório.")
    .max(64, "Nome muito longo (máximo 64 caracteres)."),
  tagline: z
    .string()
    .trim()
    .max(160, "Tagline muito longa (máximo 160 caracteres)."),
  loginMessage: z
    .string()
    .trim()
    .max(400, "Mensagem de login muito longa (máximo 400 caracteres)."),
  defaultTheme: z.enum(["light", "dark", "system"]),
});

export type BrandingForm = z.infer<typeof brandingSchema>;

/** Returns the first validation message, or null when the input is valid. */
export function firstIssue(result: {
  success: boolean;
  error?: { issues: readonly { message: string }[] };
}): string | null {
  if (result.success) {
    return null;
  }
  return result.error?.issues[0]?.message ?? "Dados inválidos.";
}
