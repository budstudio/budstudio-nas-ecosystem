import { useEffect, useState } from "react";
import { FolderOpen, Loader2, RefreshCw } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Field, Input, Select } from "@/components/ui/form";
import { useFolders, useIntegrationMutations } from "@/hooks/use-integrations";
import type {
  AccountInfo,
  ConflictResolution,
  GoogleDocHandling,
  SyncDirection,
  SyncTaskConfig,
  SyncTaskInput,
} from "@/types/integrations";

interface SyncTaskDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  task: SyncTaskConfig | null;
  accounts: AccountInfo[];
}

interface FormState {
  name: string;
  accountId: string;
  localRoot: string;
  remoteRoot: string;
  direction: SyncDirection;
  resolution: ConflictResolution;
  docHandling: GoogleDocHandling;
  filter: "allow" | "deny";
  maxFileSizeMb: number;
  allowPatterns: string;
  denyPatterns: string;
  concurrency: number;
  debounce: number;
}

const emptyForm: FormState = {
  name: "",
  accountId: "",
  localRoot: "",
  remoteRoot: "",
  direction: "bidirectional",
  resolution: "keep_both",
  docHandling: "ignore",
  filter: "deny",
  maxFileSizeMb: 0,
  allowPatterns: "",
  denyPatterns: "",
  concurrency: 3,
  debounce: 5,
};

function patternsToText(patterns: string[]): string {
  return patterns.join(", ");
}

function textToPatterns(text: string): string[] {
  return text
    .split(/[,\n]/)
    .map((item) => item.trim())
    .filter((item) => item !== "");
}

function formFromTask(task: SyncTaskConfig): FormState {
  return {
    name: task.name,
    accountId: task.account_id,
    localRoot: task.local_root,
    remoteRoot: task.remote_root,
    direction: task.direction,
    resolution: task.resolution,
    docHandling: task.doc_handling,
    filter: task.filter,
    maxFileSizeMb: task.max_file_size / (1024 * 1024),
    allowPatterns: patternsToText(task.allow_patterns),
    denyPatterns: patternsToText(task.deny_patterns),
    concurrency: task.concurrency,
    debounce: task.debounce,
  };
}

export function SyncTaskDialog({
  open,
  onOpenChange,
  task,
  accounts,
}: SyncTaskDialogProps) {
  const { createTask, updateTask } = useIntegrationMutations();
  const [form, setForm] = useState<FormState>(emptyForm);
  const [showPicker, setShowPicker] = useState(false);

  useEffect(() => {
    if (!open) return;
    if (task !== null) {
      setForm(formFromTask(task));
    } else {
      setForm({
        ...emptyForm,
        accountId: accounts[0]?.id ?? "",
      });
    }
    setShowPicker(false);
  }, [open, task, accounts]);

  const update = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm((current) => ({ ...current, [key]: value }));
  };

  const saving = createTask.isPending || updateTask.isPending;

  const submit = async () => {
    if (form.name.trim() === "") {
      toast.error("Informe um nome para a sincronização.");
      return;
    }
    if (form.accountId === "") {
      toast.error("Conecte e selecione uma conta.");
      return;
    }
    if (form.localRoot.trim() === "") {
      toast.error("Informe a pasta local do NAS.");
      return;
    }
    const payload: SyncTaskInput = {
      name: form.name.trim(),
      account_id: form.accountId,
      local_root: form.localRoot.trim(),
      remote_root: form.remoteRoot.trim(),
      direction: form.direction,
      resolution: form.resolution,
      doc_handling: form.docHandling,
      filter: form.filter,
      max_file_size: Math.max(0, Math.round(form.maxFileSizeMb * 1024 * 1024)),
      allow_patterns: textToPatterns(form.allowPatterns),
      deny_patterns: textToPatterns(form.denyPatterns),
      concurrency: form.concurrency,
      debounce: form.debounce,
    };
    try {
      if (task !== null) {
        await updateTask.mutateAsync({ id: task.id, task: payload });
        toast.success("Sincronização atualizada.");
      } else {
        await createTask.mutateAsync(payload);
        toast.success("Sincronização criada.");
      }
      onOpenChange(false);
    } catch (err: unknown) {
      toast.error(
        err instanceof Error ? err.message : "Falha ao salvar a sincronização.",
      );
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>
            {task === null ? "Nova sincronização" : "Editar sincronização"}
          </DialogTitle>
          <DialogDescription>
            O rclone executa as transferências entre a pasta local e o Google
            Drive.
          </DialogDescription>
        </DialogHeader>

        <div className="grid gap-4">
          <Field label="Nome" htmlFor="sync-name">
            <Input
              id="sync-name"
              value={form.name}
              onChange={(event) => update("name", event.target.value)}
              placeholder="Backup de fotos"
              maxLength={120}
            />
          </Field>

          <Field label="Conta de nuvem" htmlFor="sync-account">
            <Select
              id="sync-account"
              value={form.accountId}
              onChange={(event) => update("accountId", event.target.value)}
            >
              {accounts.length === 0 ? (
                <option value="">Nenhuma conta conectada</option>
              ) : null}
              {accounts.map((account) => (
                <option key={account.id} value={account.id}>
                  {account.display_name || account.email}
                </option>
              ))}
            </Select>
          </Field>

          <Field
            label="Pasta local do NAS"
            htmlFor="sync-local-root"
            hint="Caminho absoluto dentro das raízes permitidas (/srv, /media, /mnt, /run/media, /volume1)."
          >
            <Input
              id="sync-local-root"
              value={form.localRoot}
              onChange={(event) => update("localRoot", event.target.value)}
              placeholder="/srv/dados/fotos"
            />
          </Field>

          <Field
            label="Pasta remota no Drive"
            htmlFor="sync-remote-root"
            hint="Deixe vazio para a raiz do Drive. Exemplo: Backups/Fotos"
          >
            <div className="flex gap-2">
              <Input
                id="sync-remote-root"
                value={form.remoteRoot}
                onChange={(event) => update("remoteRoot", event.target.value)}
                placeholder="Backups/Fotos"
              />
              <Button
                type="button"
                variant="outline"
                disabled={form.accountId === ""}
                onClick={() => setShowPicker((value) => !value)}
              >
                <FolderOpen />
                Navegar
              </Button>
            </div>
          </Field>

          {showPicker && form.accountId !== "" ? (
            <RemoteFolderPicker
              accountId={form.accountId}
              onSelect={(folderPath) => {
                update("remoteRoot", folderPath);
                setShowPicker(false);
              }}
              onCancel={() => setShowPicker(false)}
            />
          ) : null}

          <div className="grid gap-4 sm:grid-cols-3">
            <Field label="Direção" htmlFor="sync-direction">
              <Select
                id="sync-direction"
                value={form.direction}
                onChange={(event) =>
                  update("direction", event.target.value as SyncDirection)
                }
              >
                <option value="bidirectional">Bidirecional</option>
                <option value="upload_only">Somente envio</option>
                <option value="download_only">Somente download</option>
              </Select>
            </Field>
            <Field label="Conflitos" htmlFor="sync-resolution">
              <Select
                id="sync-resolution"
                value={form.resolution}
                onChange={(event) =>
                  update("resolution", event.target.value as ConflictResolution)
                }
              >
                <option value="keep_both">Manter ambos</option>
                <option value="remote_wins">Remoto vence</option>
                <option value="local_wins">Local vence</option>
              </Select>
            </Field>
            <Field label="Google Docs" htmlFor="sync-docs">
              <Select
                id="sync-docs"
                value={form.docHandling}
                onChange={(event) =>
                  update(
                    "docHandling",
                    event.target.value as GoogleDocHandling,
                  )
                }
              >
                <option value="ignore">Ignorar</option>
                <option value="export_office_pdf">Exportar (Office/PDF)</option>
              </Select>
            </Field>
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Política de filtros" htmlFor="sync-filter">
              <Select
                id="sync-filter"
                value={form.filter}
                onChange={(event) =>
                  update("filter", event.target.value as "allow" | "deny")
                }
              >
                <option value="deny">Bloquear padrões</option>
                <option value="allow">Permitir padrões</option>
              </Select>
            </Field>
            <Field
              label="Tamanho máximo (MB)"
              htmlFor="sync-max-size"
              hint="0 = sem limite"
            >
              <Input
                id="sync-max-size"
                type="number"
                min="0"
                value={form.maxFileSizeMb}
                onChange={(event) =>
                  update("maxFileSizeMb", Number(event.target.value) || 0)
                }
              />
            </Field>
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label="Padrões permitidos"
              htmlFor="sync-allow"
              hint="Separados por vírgula. Ex.: *.jpg, *.png"
            >
              <Input
                id="sync-allow"
                value={form.allowPatterns}
                onChange={(event) =>
                  update("allowPatterns", event.target.value)
                }
                placeholder="*.jpg, *.png"
              />
            </Field>
            <Field
              label="Padrões bloqueados"
              htmlFor="sync-deny"
              hint="Separados por vírgula. Ex.: *.tmp, node_modules"
            >
              <Input
                id="sync-deny"
                value={form.denyPatterns}
                onChange={(event) => update("denyPatterns", event.target.value)}
                placeholder="*.tmp"
              />
            </Field>
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Workers simultâneos" htmlFor="sync-concurrency">
              <Input
                id="sync-concurrency"
                type="number"
                min="1"
                max="10"
                value={form.concurrency}
                onChange={(event) =>
                  update("concurrency", Number(event.target.value) || 1)
                }
              />
            </Field>
            <Field
              label="Intervalo de verificação (s)"
              htmlFor="sync-debounce"
              hint="Entre 2 e 3600 segundos"
            >
              <Input
                id="sync-debounce"
                type="number"
                min="2"
                max="3600"
                value={form.debounce}
                onChange={(event) =>
                  update("debounce", Number(event.target.value) || 5)
                }
              />
            </Field>
          </div>
        </div>

        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
          >
            Cancelar
          </Button>
          <Button
            type="button"
            loading={saving}
            onClick={() => {
              void submit();
            }}
          >
            {task === null ? "Criar sincronização" : "Salvar alterações"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function RemoteFolderPicker({
  accountId,
  onSelect,
  onCancel,
}: {
  accountId: string;
  onSelect: (path: string) => void;
  onCancel: () => void;
}) {
  const [path, setPath] = useState("");
  useEffect(() => {
    setPath("");
  }, [accountId]);
  const foldersQuery = useFolders(accountId, path);
  const folders = foldersQuery.data?.folders ?? [];
  const parentPath =
    path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "";

  return (
    <div className="rounded-2xl border border-border bg-muted/40 p-3">
      <div className="mb-2 flex items-center justify-between gap-2">
        <p className="min-w-0 truncate text-xs text-muted-foreground">
          <span className="font-mono">/{path}</span>
        </p>
        <div className="flex items-center gap-1">
          {path !== "" ? (
            <Button
              type="button"
              size="xs"
              variant="ghost"
              onClick={() => setPath(parentPath)}
            >
              Subir
            </Button>
          ) : null}
          <Button
            type="button"
            size="xs"
            variant="outline"
            onClick={() => onSelect(path)}
          >
            Usar esta pasta
          </Button>
        </div>
      </div>
      {foldersQuery.isPending ? (
        <div className="flex items-center gap-2 px-2 py-4 text-xs text-muted-foreground">
          <Loader2 className="size-4 animate-spin" aria-hidden="true" />
          Carregando pastas...
        </div>
      ) : foldersQuery.error !== null ? (
        <div className="flex items-center justify-between gap-2 px-2 py-4 text-xs text-destructive">
          <span>
            {foldersQuery.error instanceof Error
              ? foldersQuery.error.message
              : "Falha ao listar pastas."}
          </span>
          <Button
            type="button"
            size="xs"
            variant="outline"
            onClick={() => {
              void foldersQuery.refetch();
            }}
          >
            <RefreshCw />
            Tentar novamente
          </Button>
        </div>
      ) : folders.length === 0 ? (
        <p className="px-2 py-4 text-xs text-muted-foreground">
          Nenhuma subpasta nesta pasta.
        </p>
      ) : (
        <div className="flex max-h-48 flex-col gap-1 overflow-y-auto">
          {folders.map((folder) => (
            <button
              key={folder.path}
              type="button"
              onClick={() => setPath(folder.path)}
              className="flex items-center gap-2 rounded-xl px-2 py-1.5 text-left text-sm text-foreground transition-colors outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/30"
            >
              <FolderOpen className="size-4 text-muted-foreground" aria-hidden="true" />
              <span className="truncate">{folder.name}</span>
            </button>
          ))}
        </div>
      )}
      <div className="mt-2 flex justify-end">
        <Button type="button" size="xs" variant="ghost" onClick={onCancel}>
          Fechar
        </Button>
      </div>
    </div>
  );
}
