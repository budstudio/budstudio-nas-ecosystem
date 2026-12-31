import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type MouseEvent as ReactMouseEvent,
  type ReactNode,
} from "react";
import { useSearchParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Archive,
  ArchiveRestore,
  ClipboardPaste,
  Copy,
  Download,
  ExternalLink,
  FilePenLine,
  FolderOpen,
  FolderPlus,
  Info,
  Loader2Icon,
  Music,
  Pencil,
  RefreshCw,
  Share2,
  Trash2,
  Unplug,
  Usb,
} from "lucide-react";
import { FileSystem } from "@/components/extend/file-system";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuGroup,
  ContextMenuItem,
  ContextMenuLabel,
  ContextMenuSeparator,
} from "@/components/ui/context-menu";
import type {
  FileSystemFileItem,
  FileSystemFolderItem,
  FileSystemItem,
  FileSystemLoadChildrenArgs,
  FileSystemLoadChildrenResult,
} from "@/components/extend/file-system";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { EmptyState, ErrorState } from "@/components/ui/empty-state";
import { PageHeader } from "@/components/ui/page-header";

import { Skeleton } from "@/components/ui/skeleton";
import { useAuth } from "@/hooks/useAuth";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import { absoluteUrl, copyToClipboard } from "@/lib/clipboard";
import {
  formatBytes,
  formatDateTime,
  formatPercent,
} from "@/lib/format";
import {
  FilesTransferDialog,
  type FilesTransferState,
} from "@/components/files-transfer-dialog";
import type {
  FilesBrowseEntry,
  FilesBrowseResponse,
  FilesRoot,
  RemovableDevice,
} from "@/types/api";

const EMPTY_ROOTS: FilesRoot[] = [];
const EMPTY_REMOVABLE_DEVICES: RemovableDevice[] = [];

function rawFileUrl(filePath: string, download = false): string {
  return absoluteUrl(
    `/api/files/raw?path=${encodeURIComponent(filePath)}${download ? "&download=1" : ""}`,
  );
}

function ensureFolderPath(path: string): string {
  return path.endsWith("/") ? path : `${path}/`;
}

function normalizeFolderParam(value: string | null): string {
  const clean = (value ?? "").trim().replace(/^\/+|\/+$/g, "");
  return clean === "" ? "" : `${clean}/`;
}

function parentFolderPath(internalPath: string): string {
  const clean = internalPath.replace(/\/+$/, "");
  const slash = clean.lastIndexOf("/");
  return slash < 0 ? "" : `${clean.slice(0, slash)}/`;
}

function isRemovableEntry(item: FileSystemItem): boolean {
  return item.kind === "folder" && item.glyph === "removable";
}

function removableDeviceName(item: FileSystemItem): string | null {
  if (!isRemovableEntry(item)) {
    return null;
  }
  const value = item.path.replace(/^removable:/, "").replace(/\/+$/, "");
  return value === "" ? null : value;
}

type RootModel = {
  items: FileSystemFolderItem[];
  aliasToReal: Map<string, string>;
  realToAlias: Map<string, string>;
};

function buildRootModel(roots: FilesRoot[]): RootModel {
  const used = new Set<string>();
  const aliasToReal = new Map<string, string>();
  const realToAlias = new Map<string, string>();
  const items: FileSystemFolderItem[] = [];
  for (const root of roots) {
    const basename = root.path.split("/").filter(Boolean).pop() ?? "raiz";
    const rawAlias = (root.label?.trim() || basename).replace(/[/\\]/g, "-");
    let alias = rawAlias;
    let suffix = 2;
    while (used.has(alias.toLowerCase())) {
      alias = `${rawAlias}-${suffix}`;
      suffix += 1;
    }
    used.add(alias.toLowerCase());
    aliasToReal.set(alias, root.path);
    realToAlias.set(root.path, alias);
    items.push({
      kind: "folder",
      path: `${alias}/`,
      name: root.label !== undefined && root.label !== "" ? root.label : basename,
      hasChildren: true,
    });
  }
  return { items, aliasToReal, realToAlias };
}

function internalToReal(
  internalPath: string,
  aliasToReal: Map<string, string>,
): string | null {
  const clean = internalPath.replace(/^\/+|\/+$/g, "");
  if (clean === "") {
    return null;
  }
  const parts = clean.split("/");
  const alias = parts[0] ?? "";
  const root = aliasToReal.get(alias);
  if (root === undefined) {
    return null;
  }
  const rest = parts.slice(1);
  if (rest.some((part) => part === "" || part === "." || part === "..")) {
    return null;
  }
  return rest.length > 0 ? `${root}/${rest.join("/")}` : root;
}

function realToInternal(
  realPath: string,
  realToAlias: Map<string, string>,
): string | null {
  for (const [root, alias] of realToAlias) {
    if (realPath === root) {
      return `${alias}/`;
    }
    if (realPath.startsWith(`${root}/`)) {
      return `${alias}/${realPath.slice(root.length + 1)}/`;
    }
  }
  return null;
}

type EditorKind = "pdf" | "docx" | "xlsx";

const EDITOR_MIME: Record<EditorKind, string> = {
  pdf: "application/pdf",
  docx: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
  xlsx: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
};

function editorKindForFile(file: FileSystemFileItem): EditorKind | null {
  const name = (file.name ?? file.path).toLowerCase();
  if (name.endsWith(".pdf")) {
    return "pdf";
  }
  if (name.endsWith(".docx")) {
    return "docx";
  }
  if (name.endsWith(".xlsx")) {
    return "xlsx";
  }
  return null;
}

function isExtractableArchiveName(name: string): boolean {
  const lower = name.toLowerCase();
  return (
    lower.endsWith(".zip") ||
    lower.endsWith(".rar") ||
    lower.endsWith(".7z") ||
    lower.endsWith(".7zip") ||
    lower.endsWith(".tar") ||
    lower.endsWith(".tar.gz") ||
    lower.endsWith(".tgz") ||
    lower.endsWith(".tar.bz2") ||
    lower.endsWith(".tbz2")
  );
}

type PreviewKind = "video" | "audio" | "text";

const VIDEO_EXTENSIONS = new Set([
  "3gp",
  "avi",
  "flv",
  "m4v",
  "mkv",
  "mov",
  "mp4",
  "mpeg",
  "mpg",
  "ogv",
  "webm",
  "wmv",
]);
const AUDIO_EXTENSIONS = new Set([
  "aac",
  "flac",
  "m4a",
  "mp3",
  "oga",
  "ogg",
  "opus",
  "wav",
  "wma",
]);
const TEXT_EXTENSIONS = new Set([
  "bash",
  "c",
  "conf",
  "cpp",
  "cs",
  "css",
  "csv",
  "env",
  "go",
  "h",
  "hpp",
  "htm",
  "html",
  "ini",
  "java",
  "js",
  "json",
  "jsx",
  "less",
  "log",
  "markdown",
  "md",
  "mjs",
  "php",
  "properties",
  "py",
  "rb",
  "rs",
  "sass",
  "scss",
  "sh",
  "sql",
  "srt",
  "toml",
  "ts",
  "tsv",
  "tsx",
  "txt",
  "vtt",
  "xml",
  "yaml",
  "yml",
  "zsh",
]);

function previewKindForFile(file: FileSystemFileItem): PreviewKind | null {
  const mime = (file.contentType ?? "").toLowerCase();
  if (mime.startsWith("video/")) return "video";
  if (mime.startsWith("audio/")) return "audio";
  if (mime.startsWith("text/")) return "text";
  if (
    mime === "application/json" ||
    mime === "application/xml" ||
    mime === "application/javascript" ||
    mime === "application/x-sh" ||
    mime === "application/sql" ||
    mime === "application/x-yaml" ||
    mime === "application/yaml"
  ) {
    return "text";
  }
  const name = (file.name ?? file.path).toLowerCase();
  const dot = name.lastIndexOf(".");
  const extension = dot >= 0 ? name.slice(dot + 1) : "";
  if (VIDEO_EXTENSIONS.has(extension)) return "video";
  if (AUDIO_EXTENSIONS.has(extension)) return "audio";
  if (TEXT_EXTENSIONS.has(extension)) return "text";
  return null;
}

function ColumnTextPreview({ path }: { path: string }) {
  const { data, error, isLoading } = useQuery({
    queryKey: ["files-text", path],
    queryFn: ({ signal }) => api.filesText(path, signal),
    staleTime: 30_000,
  });
  if (isLoading) {
    return (
      <div className="flex h-32 items-center justify-center rounded-lg border bg-muted/40">
        <Loader2Icon className="h-4 w-4 animate-spin text-muted-foreground" aria-hidden="true" />
      </div>
    );
  }
  if (error) {
    return (
      <div className="rounded-lg border bg-muted/40 p-3 text-xs text-muted-foreground">
        {errorMessage(error)}
      </div>
    );
  }
  if (!data) return null;
  return (
    <div className="overflow-hidden rounded-lg border bg-background">
      <pre className="max-h-[28rem] overflow-auto p-3 font-mono text-xs whitespace-pre-wrap break-words text-foreground">
        {data.content}
      </pre>
      {data.truncated ? (
        <div className="border-t px-3 py-1.5 text-[11px] text-muted-foreground">
          Visualização truncada.
        </div>
      ) : null}
    </div>
  );
}

const LazyPDFEditor = lazy(() =>
  import("@/components/extend/pdf-editor").then((mod) => ({
    default: mod.PDFEditor,
  })),
);
const LazyDocxEditorPreview = lazy(() =>
  import("@/components/extend/docx-editor").then((mod) => ({
    default: mod.DocxEditorPreview,
  })),
);
const LazyXlsxEditorPreview = lazy(() =>
  import("@/components/extend/xlsx-editor").then((mod) => ({
    default: mod.XlsxEditorPreview,
  })),
);

function mapBrowseEntry(
  entry: FilesBrowseEntry,
  parentInternal: string,
): FileSystemItem {
  const updatedAt =
    entry.modified > 0
      ? new Date(entry.modified * 1000).toISOString()
      : undefined;
  if (entry.is_dir) {
    const folder: FileSystemFolderItem = {
      kind: "folder",
      path: ensureFolderPath(`${parentInternal}${entry.name}`),
      name: entry.name,
      hasChildren: true,
    };
    if (updatedAt !== undefined) {
      folder.updatedAt = updatedAt;
    }
    return folder;
  }
  const filePath = `${parentInternal}${entry.name}`;
  const file: FileSystemFileItem = {
    kind: "file",
    path: filePath,
    key: filePath,
    name: entry.name,
    size: entry.size,
  };
  if (entry.mime !== undefined && entry.mime !== "") {
    file.contentType = entry.mime;
  }
  if (updatedAt !== undefined) {
    file.updatedAt = updatedAt;
  }
  if (entry.mime?.startsWith("image/") === true) {
    file.previewImageUrl = rawFileUrl(entry.path);
  }
  const kind = previewKindForFile(file);
  if (kind === "video") {
    file.previewAspectRatio = 16 / 9;
  } else if (kind === "audio") {
    file.previewAspectRatio = 2;
  }
  return file;
}

export default function FilesPage() {
  const queryClient = useQueryClient();
  const { can } = useAuth();
  const canWrite = can("files:write");
  const [searchParams, setSearchParams] = useSearchParams();
  const [initialFolder] = useState(() =>
    normalizeFolderParam(searchParams.get("path")),
  );

  const [currentFolder, setCurrentFolder] = useState(initialFolder);
  const [fileSystemKey, setFileSystemKey] = useState(0);
  const [ejectedMountpoints, setEjectedMountpoints] = useState<Set<string>>(
    () => new Set(),
  );
  const knownRemovableMountpointsRef = useRef(new Set<string>());
  const [isFolderRestored, setIsFolderRestored] = useState(
    initialFolder === "",
  );
  const [selectedItems, setSelectedItems] = useState<FileSystemItem[]>([]);
  const [contextMenu, setContextMenu] = useState<{
    empty?: boolean;
    items: FileSystemItem[];
    x: number;
    y: number;
  } | null>(null);
  const [infoEntry, setInfoEntry] = useState<FileSystemItem | null>(null);
  const [destTarget, setDestTarget] = useState<{
    mode: "copy" | "move";
    items: FileSystemItem[];
    realPaths: string[];
  } | null>(null);
  const [destPath, setDestPath] = useState("");
  const [fileClipboard, setFileClipboard] = useState<{
    items: FileSystemItem[];
    realPaths: string[];
  } | null>(null);
  const [renameDialog, setRenameDialog] = useState<{
    item: FileSystemItem;
    realPath: string;
    value: string;
  } | null>(null);
  const [deleteDialog, setDeleteDialog] = useState<{
    items: FileSystemItem[];
    realPaths: string[];
  } | null>(null);
  const [newFolderDialog, setNewFolderDialog] = useState<{
    targetRealPath: string;
    value: string;
  } | null>(null);
  const [transfer, setTransfer] = useState<FilesTransferState | null>(null);
  const [listings, setListings] = useState<Record<string, FileSystemItem[]>>({});
  const [browserError, setBrowserError] = useState<string | null>(null);
  const [editorTarget, setEditorTarget] = useState<{
    kind: EditorKind;
    file: FileSystemFileItem;
    realPath: string;
    url: string;
  } | null>(null);
  const [editorStatus, setEditorStatus] = useState<string | null>(null);
  const [editorError, setEditorError] = useState<string | null>(null);
  const [isDark, setIsDark] = useState<boolean>(() =>
    document.documentElement.classList.contains("dark"),
  );

  const rootsQuery = useQuery({
    queryKey: ["files", "roots"],
    queryFn: ({ signal }) => api.filesRoots(signal),
  });
  const roots = rootsQuery.data?.roots ?? EMPTY_ROOTS;
  const rootModel = useMemo(() => buildRootModel(roots), [roots]);

  const removableQuery = useQuery({
    queryKey: ["files", "removable"],
    queryFn: ({ signal }) => api.filesRemovable(signal),
    refetchInterval: 5000,
  });
  const removableDevices = removableQuery.data?.devices ?? EMPTY_REMOVABLE_DEVICES;

  const fetchFolderItems = useCallback(
    async (internalPath: string): Promise<FileSystemItem[]> => {
      const real = internalToReal(internalPath, rootModel.aliasToReal);
      if (real === null) {
        toast.error("Raiz não encontrada.");
        throw new Error("Raiz não encontrada.");
      }
      const data = await queryClient.fetchQuery<FilesBrowseResponse>({
        queryKey: ["files", "browse", real],
        queryFn: ({ signal }) => api.filesBrowse(real, signal),
      });
      return data.entries.map((entry) =>
        mapBrowseEntry(entry, ensureFolderPath(internalPath)),
      );
    },
    [queryClient, rootModel.aliasToReal],
  );

  const loadFolder = useCallback(
    async (internalPath: string) => {
      const folder = ensureFolderPath(internalPath);
      const items = await fetchFolderItems(folder);
      setListings((previous) => ({ ...previous, [folder]: items }));
    },
    [fetchFolderItems],
  );

  const loadFolderChain = useCallback(
    async (target: string): Promise<string> => {
      const clean = target.replace(/^\/+|\/+$/g, "");
      if (clean === "") return "";
      const segments = clean.split("/");
      let lastLoaded = "";
      for (let index = 1; index <= segments.length; index += 1) {
        const folder = ensureFolderPath(segments.slice(0, index).join("/"));
        try {
          await loadFolder(folder);
          lastLoaded = folder;
        } catch {
          break;
        }
      }
      return lastLoaded;
    },
    [loadFolder],
  );

  useEffect(() => {
    if (isFolderRestored) return;
    if (!rootsQuery.isSuccess) return;
    let isCurrent = true;
    void (async () => {
      const restored = await loadFolderChain(initialFolder);
      if (!isCurrent) return;
      setCurrentFolder(restored);
      if (restored !== initialFolder) {
        setSearchParams(
          (previous) => {
            const next = new URLSearchParams(previous);
            if (restored === "") next.delete("path");
            else next.set("path", restored);
            return next;
          },
          { replace: true },
        );
      }
      setIsFolderRestored(true);
    })();
    return () => {
      isCurrent = false;
    };
  }, [initialFolder, isFolderRestored, loadFolderChain, rootsQuery.isSuccess, setSearchParams]);

  const handlePathChange = useCallback(
    (path: string) => {
      const normalized = normalizeFolderParam(path);
      setCurrentFolder(normalized);
      setSearchParams(
        (previous) => {
          const next = new URLSearchParams(previous);
          if (normalized === "") next.delete("path");
          else next.set("path", normalized);
          return next;
        },
        { replace: true },
      );
    },
    [setSearchParams],
  );

  const reloadFolder = useCallback(
    async (internalPath: string) => {
      const folder = ensureFolderPath(internalPath);
      const real = internalToReal(folder, rootModel.aliasToReal);
      if (real !== null) {
        await queryClient.invalidateQueries({
          queryKey: ["files", "browse", real],
        });
      }
      const items = await fetchFolderItems(folder);
      setListings((previous) => ({ ...previous, [folder]: items }));
    },
    [fetchFolderItems, queryClient, rootModel.aliasToReal],
  );

  const pruneListings = useCallback((internalPath: string) => {
    const prefix = ensureFolderPath(internalPath);
    setListings((previous) => {
      const next = { ...previous };
      for (const key of Object.keys(next)) {
        if (key === prefix || key.startsWith(prefix)) {
          delete next[key];
        }
      }
      return next;
    });
  }, []);

  const refreshAfterMutation = useCallback(
    async (prunedPrefix?: string, clearSelection = false) => {
      const prefix =
        prunedPrefix !== undefined ? ensureFolderPath(prunedPrefix) : null;
      const isUnderPrefix = (folder: string) =>
        prefix !== null && (folder === prefix || folder.startsWith(prefix));
      const targets = new Set<string>();
      const addTarget = (folder: string) => {
        const normalized = ensureFolderPath(folder);
        if (normalized !== "" && !isUnderPrefix(normalized)) {
          targets.add(normalized);
        }
      };
      if (currentFolder !== "") {
        addTarget(currentFolder);
      }
      for (const selectedItem of selectedItems) {
        if (selectedItem.kind === "folder") {
          addTarget(selectedItem.path);
        } else {
          const parent = parentFolderPath(selectedItem.path);
          if (parent !== "") addTarget(parent);
        }
      }
      for (const key of Object.keys(listings)) {
        addTarget(key);
      }
      if (clearSelection) {
        setSelectedItems([]);
      }
      if (prunedPrefix !== undefined) {
        pruneListings(prunedPrefix);
      }
      await Promise.all(
        Array.from(targets).map(async (folder) => {
          try {
            await reloadFolder(folder);
          } catch (err) {
            if (errorMessage(err) !== "Raiz não encontrada.") {
          setBrowserError(errorMessage(err));
        }
          }
        }),
      );
      void queryClient.invalidateQueries({ queryKey: ["files", "roots"] });
    },
    [
      currentFolder,
      listings,
      pruneListings,
      queryClient,
      reloadFolder,
      selectedItems,
    ],
  );

  const mkdirMutation = useMutation({
    mutationFn: (input: { path: string; name: string }) =>
      api.filesMkdir(input),
    onSuccess: async () => {
      setBrowserError(null);
      setNewFolderDialog(null);
      await refreshAfterMutation();
    },
    onError: (err) => {
      if (errorMessage(err) !== "Raiz não encontrada.") {
          setBrowserError(errorMessage(err));
        }
    },
  });

  const renameMutation = useMutation({
    mutationFn: (input: { path: string; name: string; internalPath: string }) =>
      api.filesRename({ path: input.path, name: input.name }),
    onSuccess: async (_data, input) => {
      setBrowserError(null);
      setRenameDialog(null);
      await refreshAfterMutation(input.internalPath, true);
    },
    onError: (err) => {
      if (errorMessage(err) !== "Raiz não encontrada.") {
          setBrowserError(errorMessage(err));
        }
    },
  });

  const deleteMutation = useMutation({
    mutationFn: (input: { paths: string[]; internalPaths: string[] }) =>
      api.filesDelete({ paths: input.paths }),
    onSuccess: async (data, input) => {
      setBrowserError(null);
      setDeleteDialog(null);
      for (const internalPath of input.internalPaths) {
        pruneListings(internalPath);
      }
      toast.success(
        input.paths.length > 1
          ? `${input.paths.length} itens movidos para a lixeira.`
          : data.recycled !== undefined
            ? "Item movido para a lixeira."
            : "Itens movidos para a lixeira.",
      );
      await refreshAfterMutation(undefined, true);
    },
    onError: (err) => {
      if (errorMessage(err) !== "Raiz não encontrada.") {
          setBrowserError(errorMessage(err));
        }
    },
  });

  const compressMutation = useMutation({
    mutationFn: (paths: string[]) => api.filesCompress({ paths }),
    onSuccess: async () => {
      toast.success("Arquivo compactado.");
      await refreshAfterMutation();
    },
    onError: (err) => {
      toast.error(errorMessage(err));
    },
  });

  const extractMutation = useMutation({
    mutationFn: async (input: { paths: string[] }) => {
      let last: Awaited<ReturnType<typeof api.filesExtract>> | null = null;
      for (const path of input.paths) {
        last = await api.filesExtract({ path });
      }
      if (last === null) {
        throw new Error("Nenhum arquivo para extrair.");
      }
      return { ...last, count: input.paths.length };
    },
    onSuccess: async (data) => {
      toast.success(
        data.count > 1
          ? `${data.count} arquivos extraídos.`
          : "Arquivo extraído.",
      );
      await refreshAfterMutation();
      if (data.count !== 1) {
        return;
      }
      const internal = realToInternal(data.path, rootModel.realToAlias);
      if (internal !== null) {
        const folderPath = ensureFolderPath(internal);
        const name =
          data.path.replace(/\/+$/, "").split("/").pop() ?? folderPath;
        setSelectedItems([{ kind: "folder", name, path: folderPath }]);
      }
    },
    onError: (err) => {
      toast.error(errorMessage(err));
    },
  });

  const copyMutation = useMutation({
    mutationFn: async (input: {
      paths: string[];
      dest_dir: string;
      internalPaths: string[];
      names: string[];
    }) => {
      const total = input.paths.length;
      setTransfer({
        title: "Copiando itens",
        description: `${total} ${total === 1 ? "item" : "itens"}`,
        total,
        completed: 0,
        status: "running",
      });
      for (let i = 0; i < input.paths.length; i++) {
        const path = input.paths[i];
        if (path === undefined) continue;
        const name = input.names[i] ?? path.split("/").pop() ?? "item";
        setTransfer((prev) =>
          prev === null
            ? prev
            : {
                ...prev,
                currentItem: `Copiando “${name}”`,
                completed: i,
                total,
                status: "running",
              },
        );
        await api.filesCopy({ paths: [path], dest_dir: input.dest_dir });
        setTransfer((prev) =>
          prev === null
            ? prev
            : { ...prev, completed: i + 1, total, status: "running" },
        );
      }
      return input;
    },
    onSuccess: async (_data, input) => {
      setTransfer((prev) =>
        prev === null
          ? prev
          : {
              ...prev,
              completed: input.paths.length,
              total: input.paths.length,
              currentItem: "Cópia concluída",
              status: "success",
            },
      );
      toast.success("Copiado com sucesso.");
      await refreshAfterMutation();
      const internalDest = realToInternal(input.dest_dir, rootModel.realToAlias);
      if (internalDest !== null) {
        try {
          await reloadFolder(internalDest);
        } catch {
          // ignore
        }
      }
      setDestTarget(null);
    },
    onError: (err) => {
      const message = errorMessage(err);
      setTransfer((prev) =>
        prev === null
          ? prev
          : { ...prev, status: "error", error: message },
      );
      toast.error(message);
    },
  });

  const moveMutation = useMutation({
    mutationFn: async (input: {
      paths: string[];
      dest_dir: string;
      internalPaths: string[];
      names: string[];
    }) => {
      const total = input.paths.length;
      setTransfer({
        title: "Movendo itens",
        description: `${total} ${total === 1 ? "item" : "itens"}`,
        total,
        completed: 0,
        status: "running",
      });
      for (let i = 0; i < input.paths.length; i++) {
        const path = input.paths[i];
        if (path === undefined) continue;
        const name = input.names[i] ?? path.split("/").pop() ?? "item";
        setTransfer((prev) =>
          prev === null
            ? prev
            : {
                ...prev,
                currentItem: `Movendo “${name}”`,
                completed: i,
                total,
                status: "running",
              },
        );
        await api.filesMove({ paths: [path], dest_dir: input.dest_dir });
        setTransfer((prev) =>
          prev === null
            ? prev
            : { ...prev, completed: i + 1, total, status: "running" },
        );
      }
      return input;
    },
    onSuccess: async (_data, input) => {
      setTransfer((prev) =>
        prev === null
          ? prev
          : {
              ...prev,
              completed: input.paths.length,
              total: input.paths.length,
              currentItem: "Movimentação concluída",
              status: "success",
            },
      );
      toast.success("Movido com sucesso.");
      for (const internalPath of input.internalPaths) {
        pruneListings(internalPath);
      }
      await refreshAfterMutation(undefined, true);
      const internalDest = realToInternal(input.dest_dir, rootModel.realToAlias);
      if (internalDest !== null) {
        try {
          await reloadFolder(internalDest);
        } catch {
          // ignore
        }
      }
      setDestTarget(null);
    },
    onError: (err) => {
      const message = errorMessage(err);
      setTransfer((prev) =>
        prev === null
          ? prev
          : { ...prev, status: "error", error: message },
      );
      toast.error(message);
      // The list tree applies drag-and-drop moves optimistically to its model;
      // reloading the visible folders snaps it back to the server state.
      void refreshAfterMutation();
    },
  });

  const destQuery = useQuery({
    queryKey: ["files", "browse", destPath],
    queryFn: ({ signal }) => api.filesBrowse(destPath, signal),
    enabled: destTarget !== null && destPath !== "",
  });

  const shareLinkMutation = useMutation({
    mutationFn: (input: {
      path: string;
      label: string;
    }) =>
      api.filesCreateLink({
        path: input.path,
        label: input.label,
        expires_in_hours: 168,
      }),
    onSuccess: () => {
      toast.success("Link de compartilhamento criado.");
    },
    onError: (err) => {
      toast.error(errorMessage(err));
    },
  });

  const editorSaveMutation = useMutation({
    mutationFn: (input: {
      path: string;
      buffer: ArrayBuffer | Uint8Array;
      contentType: string;
    }) => {
      const bytes =
        input.buffer instanceof Uint8Array
          ? new Uint8Array(input.buffer)
          : new Uint8Array(input.buffer);
      const blob = new Blob([bytes], { type: input.contentType });
      return api.filesWrite(input.path, blob, input.contentType);
    },
    onSuccess: async () => {
      setEditorStatus("Arquivo salvo no NAS.");
      setEditorError(null);
      if (currentFolder !== "") {
        try {
          await reloadFolder(currentFolder);
        } catch (err) {
          if (errorMessage(err) !== "Raiz não encontrada.") {
          setBrowserError(errorMessage(err));
        }
        }
      }
    },
    onError: (err) => {
      setEditorError(errorMessage(err));
      setEditorStatus(null);
    },
  });

  const ejectMutation = useMutation({
    mutationFn: (device: string) => api.filesEjectRemovable(device),
    onSuccess: async () => {
      const device = removableDevices.find(
        (item) =>
          item.device === ejectMutation.variables ||
          item.name === ejectMutation.variables,
      );
      const mountpoints = new Set<string>();
      if (device?.mountpoint !== undefined && device.mountpoint !== "") {
        mountpoints.add(device.mountpoint.replace(/\/+$/, ""));
      }
      for (const volume of device?.volumes ?? []) {
        if (volume.mountpoint !== undefined && volume.mountpoint !== "") {
          mountpoints.add(volume.mountpoint.replace(/\/+$/, ""));
        }
      }
      if (mountpoints.size > 0) {
        setEjectedMountpoints((previous) => {
          const next = new Set(previous);
          for (const mountpoint of mountpoints) {
            next.add(mountpoint);
          }
          return next;
        });
      }
      toast.success("Dispositivo ejetado com segurança.");
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["files", "removable"] }),
        queryClient.invalidateQueries({ queryKey: ["files", "roots"] }),
      ]);
    },
    onError: (err) => {
      toast.error(errorMessage(err));
    },
  });

  const removableItems = useMemo<FileSystemFolderItem[]>(() => {
    const mountedRootPaths = new Set(roots.map((root) => root.path));
    return removableDevices
      .filter(
        (device) =>
          !(
            device.mounted &&
            device.mountpoint !== undefined &&
            mountedRootPaths.has(device.mountpoint)
          ),
      )
      .map((device) => {
      const name =
        device.model !== undefined && device.model !== ""
          ? device.model
          : device.label !== undefined && device.label !== ""
            ? device.label
            : `Dispositivo ${device.name}`;
      const usage = device.volumes.find(
        (volume) => volume.usage !== undefined && volume.usage.total_bytes > 0,
      )?.usage;
      const descriptionParts = [formatBytes(device.size_bytes)];
      if (usage !== undefined) {
        descriptionParts.push(`${formatPercent(usage.used_pct)} usado`);
        descriptionParts.push(`${formatBytes(usage.avail_bytes)} livres`);
      } else if (device.mounted) {
        descriptionParts.push("uso indisponível");
      } else {
        descriptionParts.push("não montado");
      }
      const detailParts = [
        device.device,
        device.vendor,
        device.serial !== undefined && device.serial !== ""
          ? `S/N ${device.serial}`
          : undefined,
        device.label !== undefined && device.label !== ""
          ? `Rótulo ${device.label}`
          : undefined,
        device.fstype !== undefined && device.fstype !== ""
          ? device.fstype.toUpperCase()
          : undefined,
        device.mountpoint !== undefined && device.mountpoint !== ""
          ? device.mountpoint
          : undefined,
        usage !== undefined
          ? `${formatBytes(usage.used_bytes)} usados de ${formatBytes(usage.total_bytes)} · ${formatBytes(usage.avail_bytes)} disponíveis`
          : `Capacidade ${formatBytes(device.size_bytes)}`,
      ].filter((value): value is string => value !== undefined && value !== "");
      return {
        kind: "folder",
        path: `removable:${device.name}/`,
        name,
        description: descriptionParts.join(" · "),
        details: detailParts.join(" · "),
        openable: false,
        glyph: "removable",
        removableDevice: device.device,
        action: {
          label: "Ejetar com segurança",
          loading:
            ejectMutation.isPending &&
            ejectMutation.variables === device.device,
          disabled:
            ejectMutation.isPending &&
            ejectMutation.variables !== device.device,
          onClick: () => {
            ejectMutation.mutate(device.device);
          },
        },
      };
    });
  }, [removableDevices, ejectMutation, roots]);

  const removableByMountpoint = useMemo(() => {
    const map = new Map<string, (typeof removableDevices)[number]>();
    for (const device of removableDevices) {
      if (device.mountpoint !== undefined && device.mountpoint !== "") {
        map.set(device.mountpoint.replace(/\/+$/, ""), device);
      }
      for (const volume of device.volumes) {
        if (volume.mountpoint !== undefined && volume.mountpoint !== "") {
          map.set(volume.mountpoint.replace(/\/+$/, ""), device);
        }
      }
    }
    return map;
  }, [removableDevices]);

  useEffect(() => {
    for (const device of removableDevices) {
      if (device.mountpoint !== undefined && device.mountpoint !== "") {
        knownRemovableMountpointsRef.current.add(device.mountpoint.replace(/\/+$/, ""));
      }
      for (const volume of device.volumes) {
        if (volume.mountpoint !== undefined && volume.mountpoint !== "") {
          knownRemovableMountpointsRef.current.add(volume.mountpoint.replace(/\/+$/, ""));
        }
      }
    }
    setEjectedMountpoints((previous) => {
      if (previous.size === 0) return previous;
      const mounted = new Set<string>();
      for (const device of removableDevices) {
        if (device.mounted && device.mountpoint !== undefined && device.mountpoint !== "") {
          mounted.add(device.mountpoint.replace(/\/+$/, ""));
        }
        for (const volume of device.volumes) {
          if (volume.mounted && volume.mountpoint !== undefined && volume.mountpoint !== "") {
            mounted.add(volume.mountpoint.replace(/\/+$/, ""));
          }
        }
      }
      let changed = false;
      const next = new Set(previous);
      for (const mountpoint of previous) {
        if (mounted.has(mountpoint)) {
          next.delete(mountpoint);
          changed = true;
        }
      }
      return changed ? next : previous;
    });
  }, [removableDevices]);

  useEffect(() => {
    if (currentFolder === "") return;
    const real = internalToReal(
      ensureFolderPath(currentFolder),
      rootModel.aliasToReal,
    );
    const rootAlias = currentFolder.split("/")[0] ?? "";
    const rootReal = rootModel.aliasToReal.get(rootAlias);
    const normalizedRootReal = rootReal?.replace(/\/+$/, "");
    const isStaleRemovable =
      normalizedRootReal !== undefined &&
      (ejectedMountpoints.has(normalizedRootReal) ||
        (knownRemovableMountpointsRef.current.has(normalizedRootReal) &&
          !removableByMountpoint.has(normalizedRootReal)));
    if (real !== null && !isStaleRemovable) return;
    setCurrentFolder("");
    setListings({});
    setFileSystemKey((value) => value + 1);
  }, [currentFolder, rootModel.aliasToReal, removableByMountpoint, ejectedMountpoints]);

  const enhancedRootItems = useMemo<FileSystemFolderItem[]>(() => {
    return rootModel.items.flatMap((item) => {
      const alias = item.path.replace(/\/+$/, "");
      const realPath = rootModel.aliasToReal.get(alias);
      const normalizedRealPath = realPath?.replace(/\/+$/, "");
      if (
        normalizedRealPath !== undefined &&
        (ejectedMountpoints.has(normalizedRealPath) ||
          (knownRemovableMountpointsRef.current.has(normalizedRealPath) &&
            !removableByMountpoint.has(normalizedRealPath)))
      ) {
        return [];
      }
      const device =
        normalizedRealPath !== undefined
          ? removableByMountpoint.get(normalizedRealPath)
          : undefined;
      if (device === undefined) {
        return [item];
      }
      const usage = device.volumes.find(
        (volume) => volume.usage !== undefined && volume.usage.total_bytes > 0,
      )?.usage;
      const descriptionParts = [formatBytes(device.size_bytes)];
      if (usage !== undefined) {
        descriptionParts.push(`${formatPercent(usage.used_pct)} usado`);
        descriptionParts.push(`${formatBytes(usage.avail_bytes)} livres`);
      } else if (device.mounted) {
        descriptionParts.push("uso indisponível");
      } else {
        descriptionParts.push("não montado");
      }
      const detailParts = [
        device.device,
        device.vendor,
        device.serial !== undefined && device.serial !== ""
          ? `S/N ${device.serial}`
          : undefined,
        device.label !== undefined && device.label !== ""
          ? `Rótulo ${device.label}`
          : undefined,
        device.fstype !== undefined && device.fstype !== ""
          ? device.fstype.toUpperCase()
          : undefined,
        device.mountpoint !== undefined && device.mountpoint !== ""
          ? device.mountpoint
          : undefined,
        usage !== undefined
          ? `${formatBytes(usage.used_bytes)} usados de ${formatBytes(usage.total_bytes)} · ${formatBytes(usage.avail_bytes)} disponíveis`
          : `Capacidade ${formatBytes(device.size_bytes)}`,
      ].filter((value): value is string => value !== undefined && value !== "");
      const removableName =
        device.model !== undefined && device.model !== ""
          ? device.model
          : device.label !== undefined && device.label !== ""
            ? device.label
            : `Dispositivo ${device.name}`;
      return [
        {
        ...item,
        name: removableName,
        glyph: "removable",
        removableDevice: device.device,
        description: descriptionParts.join(" · "),
        details: detailParts.join(" · "),
        action: {
          label: "Ejetar com segurança",
          loading:
            ejectMutation.isPending &&
            ejectMutation.variables === device.device,
          disabled:
            ejectMutation.isPending &&
            ejectMutation.variables !== device.device,
          onClick: () => {
            ejectMutation.mutate(device.device);
          },
        },
        },
      ];
    });
  }, [
    rootModel.items,
    rootModel.aliasToReal,
    removableByMountpoint,
    ejectedMountpoints,
    ejectMutation,
  ]);

  const items = useMemo<FileSystemItem[]>(() => {
    const manifest: FileSystemItem[] = [
      ...enhancedRootItems,
      ...removableItems,
    ];
    for (const list of Object.values(listings)) {
      manifest.push(...list);
    }
    return manifest;
  }, [enhancedRootItems, removableItems, listings]);

  const itemsByPath = useMemo(() => {
    const map = new Map<string, FileSystemItem>();
    for (const item of items) {
      map.set(item.path, item);
    }
    return map;
  }, [items]);

  const loadChildren = useCallback(
    async (
      args: FileSystemLoadChildrenArgs,
    ): Promise<FileSystemLoadChildrenResult> => {
      try {
        await loadFolder(args.path);
        setBrowserError(null);
        return { items: [] };
      } catch (err) {
        if (errorMessage(err) !== "Raiz não encontrada.") {
          setBrowserError(errorMessage(err));
        }
        throw err;
      }
    },
    [loadFolder],
  );

  const getFileUrl = useCallback(
    (file: FileSystemFileItem): string => {
      const real = internalToReal(file.path, rootModel.aliasToReal);
      return real !== null ? rawFileUrl(real) : "";
    },
    [rootModel.aliasToReal],
  );

  const renderColumnPreview = useCallback(
    (file: FileSystemFileItem): ReactNode => {
      const kind = previewKindForFile(file);
      if (kind === null) return null;
      const real = internalToReal(file.path, rootModel.aliasToReal);
      if (real === null) return null;
      if (kind === "video") {
        return (
          <div className="overflow-hidden rounded-lg border bg-black">
            <video
              src={rawFileUrl(real)}
              controls
              playsInline
              preload="metadata"
              className="aspect-video w-full"
            />
          </div>
        );
      }
      if (kind === "audio") {
        return (
          <div className="flex flex-col items-center gap-3 rounded-lg border bg-muted/40 p-4">
            <Music className="h-8 w-8 text-muted-foreground" aria-hidden="true" />
            <audio
              src={rawFileUrl(real)}
              controls
              preload="metadata"
              className="w-full"
            />
          </div>
        );
      }
      return <ColumnTextPreview path={real} />;
    },
    [rootModel.aliasToReal],
  );

  const entryIsRoot = (item: FileSystemItem): boolean =>
    item.kind === "folder" &&
    !isRemovableEntry(item) &&
    !item.path.replace(/\/+$/, "").includes("/");

  const currentFolderName =
    currentFolder === ""
      ? "Arquivos"
      : (itemsByPath.get(ensureFolderPath(currentFolder))?.name ??
          currentFolder.replace(/\/+$/, "").split("/").pop() ??
          "Pasta atual");
  const contextIsEmpty = contextMenu?.empty === true;
  const contextItems = contextIsEmpty ? [] : (contextMenu?.items ?? []);
  const contextSingle =
    contextItems.length === 1 ? (contextItems[0] ?? null) : null;
  const contextRealPaths = contextItems.map((item) =>
    internalToReal(item.path, rootModel.aliasToReal),
  );
  const contextRemovableDevice =
    contextSingle === null
      ? null
      : contextSingle.kind === "folder" && contextSingle.removableDevice !== undefined
        ? contextSingle.removableDevice
        : removableDeviceName(contextSingle);
  const contextEditorKind =
    contextSingle?.kind === "file" ? editorKindForFile(contextSingle) : null;
  const contextExtractableItems = contextItems.filter(
    (item) =>
      item.kind === "file" &&
      isExtractableArchiveName(item.name ?? item.path),
  );
  const contextCopyableItems = contextItems.filter(
    (item) => !entryIsRoot(item) && !isRemovableEntry(item),
  );
  const contextDeletableItems = contextItems.filter(
    (item) => !entryIsRoot(item) && !isRemovableEntry(item),
  );
  const contextCompressableItems = contextItems.filter(
    (item) => !entryIsRoot(item) && !isRemovableEntry(item),
  );
  const currentFolderRealPath =
    currentFolder === ""
      ? null
      : internalToReal(ensureFolderPath(currentFolder), rootModel.aliasToReal);
  const contextCreateFolderPath = contextIsEmpty
    ? currentFolderRealPath
    : contextSingle === null
      ? null
      : contextSingle.kind === "folder" && !isRemovableEntry(contextSingle)
        ? (contextRealPaths[0] ?? null)
        : null;
  const contextPasteRealPath = contextIsEmpty
    ? currentFolderRealPath
    : contextSingle?.kind === "folder" && !isRemovableEntry(contextSingle)
      ? (contextRealPaths[0] ?? null)
      : null;
  const contextAnchor = useMemo(
    () =>
      contextMenu === null
        ? undefined
        : {
            getBoundingClientRect: () =>
              DOMRect.fromRect({
                height: 0,
                width: 0,
                x: contextMenu.x,
                y: contextMenu.y,
              }),
          },
    [contextMenu],
  );

  const handleCreateFolder = (targetRealPath: string | null) => {
    if (!canWrite || targetRealPath === null) {
      return;
    }
    setNewFolderDialog({ targetRealPath, value: "" });
  };

  const handleRefreshCurrent = async () => {
    setContextMenu(null);
    try {
      if (currentFolder === "") {
        await Promise.all([
          rootsQuery.refetch(),
          removableQuery.refetch(),
        ]);
      } else {
        await reloadFolder(currentFolder);
      }
    } catch (err) {
      if (errorMessage(err) !== "Raiz não encontrada.") {
          setBrowserError(errorMessage(err));
        }
    }
  };

  const handleFileAreaContextMenu = (
    event: ReactMouseEvent<HTMLDivElement>,
  ) => {
    const native = event.nativeEvent;
    const path =
      typeof native.composedPath === "function" ? native.composedPath() : [];
    let found: FileSystemItem | undefined;
    for (const node of path) {
      if (!(node instanceof HTMLElement)) {
        continue;
      }
      const direct = node.dataset.fsPath;
      if (direct !== undefined) {
        found = itemsByPath.get(direct);
        if (found !== undefined) break;
      }
      const relative = node.dataset.itemPath;
      if (relative !== undefined) {
        const absolute = `${currentFolder}${relative}`;
        const candidates = [absolute, ensureFolderPath(absolute)];
        for (const candidate of candidates) {
          const item = itemsByPath.get(candidate);
          if (item !== undefined) {
            found = item;
            break;
          }
        }
        if (found !== undefined) break;
      }
    }
    if (found === undefined) {
      event.preventDefault();
      setContextMenu({
        empty: true,
        items: [],
        x: event.clientX,
        y: event.clientY,
      });
      return;
    }
    event.preventDefault();
    const alreadySelected = selectedItems.some(
      (item) => item.path === found.path,
    );
    const items =
      alreadySelected && selectedItems.length > 0 ? selectedItems : [found];
    if (!alreadySelected) {
      setSelectedItems(items);
    }
    setContextMenu({
      empty: false,
      items,
      x: event.clientX,
      y: event.clientY,
    });
  };

  const entryRealPath = (item: FileSystemItem): string | null =>
    internalToReal(item.path, rootModel.aliasToReal);

  const handleEntryInfo = (item: FileSystemItem) => {
    setInfoEntry(item);
  };

  const handleItemsDownload = (items: FileSystemItem[]) => {
    const realEntries = items
      .map((item) => ({ item, real: entryRealPath(item) }))
      .filter(
        (entry): entry is { item: FileSystemItem; real: string } =>
          entry.real !== null,
      );
    if (realEntries.length === 0) {
      return;
    }
    const first = realEntries[0];
    if (first === undefined) {
      return;
    }
    const anchor = document.createElement("a");
    if (realEntries.length === 1) {
      if (first.item.kind === "folder") {
        anchor.href = absoluteUrl(
          `/api/files/archive?path=${encodeURIComponent(first.real)}`,
        );
        anchor.download = `${first.item.name ?? "pasta"}.zip`;
      } else {
        anchor.href = rawFileUrl(first.real, true);
        anchor.download = first.item.name ?? "arquivo";
      }
    } else {
      const params = realEntries
        .map((entry) => `path=${encodeURIComponent(entry.real)}`)
        .join("&");
      anchor.href = absoluteUrl(`/api/files/archive?${params}`);
      anchor.download = "arquivos.zip";
    }
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
  };

  const handleItemsCompress = (items: FileSystemItem[]) => {
    const reals = items
      .filter((item) => !entryIsRoot(item) && !isRemovableEntry(item))
      .map((item) => entryRealPath(item))
      .filter((real): real is string => real !== null);
    if (reals.length === 0) {
      return;
    }
    compressMutation.mutate(reals);
  };

  const handleItemsExtract = (items: FileSystemItem[]) => {
    const reals = items
      .filter(
        (item) =>
          item.kind === "file" &&
          isExtractableArchiveName(item.name ?? item.path),
      )
      .map((item) => entryRealPath(item))
      .filter((real): real is string => real !== null);
    if (reals.length === 0) {
      return;
    }
    extractMutation.mutate({ paths: reals });
  };


  const handleEntryShare = (item: FileSystemItem) => {
    const real = entryRealPath(item);
    if (real === null) {
      return;
    }
    shareLinkMutation.mutate({
      path: real,
      label: item.name ?? "",
    });
  };

  const smbUrlFor = (realPath: string): string | null => {
    const root = roots.find(
      (candidate) =>
        realPath === candidate.path ||
        realPath.startsWith(`${candidate.path}/`),
    );
    if (root === undefined) {
      return null;
    }
    const share = root.path.split("/").filter(Boolean).pop() ?? "";
    const rest = realPath.slice(root.path.length).replace(/^\/+/, "");
    const host = window.location.hostname;
    return `smb://${host}/${share}${rest !== "" ? `/${rest}` : ""}`;
  };

  const handleEntrySmb = (item: FileSystemItem) => {
    const real = entryRealPath(item);
    if (real === null) {
      return;
    }
    const url = smbUrlFor(real);
    if (url === null) {
      toast.error("Não foi possível montar o caminho SMB.");
      return;
    }
    void copyToClipboard(url).then((ok) => {
      if (ok) {
        toast.success("Caminho SMB copiado.");
      } else {
        toast.error("Não foi possível copiar.");
      }
    });
  };

  const handleEntryCopyPath = (item: FileSystemItem) => {
    const real = entryRealPath(item);
    if (real === null) {
      return;
    }
    void copyToClipboard(real).then((ok) => {
      if (ok) {
        toast.success("Caminho copiado.");
      } else {
        toast.error("Não foi possível copiar.");
      }
    });
  };

  const handleItemsCopyClipboard = (items: FileSystemItem[]) => {
    const copyable = items.filter(
      (item) => !entryIsRoot(item) && !isRemovableEntry(item),
    );
    const realPaths = copyable
      .map((item) => entryRealPath(item))
      .filter((real): real is string => real !== null);
    if (copyable.length === 0 || realPaths.length !== copyable.length) {
      return;
    }
    setFileClipboard({ items: copyable, realPaths });
    toast.success(
      copyable.length > 1
        ? `${copyable.length} itens copiados.`
        : "Item copiado.",
    );
  };

  const handlePasteClipboard = () => {
    if (
      fileClipboard === null ||
      contextPasteRealPath === null ||
      !canWrite
    ) {
      return;
    }
    copyMutation.mutate({
      paths: fileClipboard.realPaths,
      dest_dir: contextPasteRealPath,
      internalPaths: fileClipboard.items.map((item) => item.path),
      names: fileClipboard.items.map(
        (item) => item.name ?? item.path.replace(/\/+$/, "").split("/").pop() ?? "item",
      ),
    });
  };

  const handleMoveItems = (input: {
    items: FileSystemItem[];
    destination: FileSystemFolderItem;
  }) => {
    if (!canWrite) {
      return;
    }
    const destInternal = ensureFolderPath(input.destination.path);
    const destReal = internalToReal(destInternal, rootModel.aliasToReal);
    if (destReal === null) {
      toast.error("Destino inválido.");
      return;
    }
    const movable = input.items.filter(
      (item) =>
        !entryIsRoot(item) &&
        ensureFolderPath(parentFolderPath(item.path)) !== destInternal,
    );
    if (movable.length === 0) {
      return;
    }
    const realPaths = movable
      .map((item) => entryRealPath(item))
      .filter((real): real is string => real !== null);
    if (realPaths.length !== movable.length) {
      return;
    }
    moveMutation.mutate({
      paths: realPaths,
      dest_dir: destReal,
      internalPaths: movable.map((item) => item.path),
      names: movable.map(
        (item) => item.name ?? item.path.replace(/\/+$/, "").split("/").pop() ?? "item",
      ),
    });
  };

  const handleEntryRename = (item: FileSystemItem) => {
    if (!canWrite || entryIsRoot(item) || isRemovableEntry(item)) {
      return;
    }
    const real = entryRealPath(item);
    if (real === null) {
      return;
    }
    const currentName =
      item.name ?? (item.path.replace(/\/+$/, "").split("/").pop() ?? "");
    setRenameDialog({ item, realPath: real, value: currentName });
  };

  const handleItemsDelete = (items: FileSystemItem[]) => {
    if (!canWrite) {
      return;
    }
    const deletable = items.filter(
      (item) => !entryIsRoot(item) && !isRemovableEntry(item),
    );
    const realPaths = deletable
      .map((item) => entryRealPath(item))
      .filter((real): real is string => real !== null);
    if (deletable.length === 0 || realPaths.length !== deletable.length) {
      return;
    }
    setDeleteDialog({
      items: deletable,
      realPaths,
    });
  };

  const handleEntryEdit = (item: FileSystemItem) => {
    if (item.kind !== "file") {
      return;
    }
    const real = entryRealPath(item);
    if (real === null) {
      return;
    }
    const kind = editorKindForFile(item);
    if (kind === null) {
      return;
    }
    setEditorTarget({
      kind,
      file: item,
      realPath: real,
      url: rawFileUrl(real),
    });
    setEditorStatus(null);
    setEditorError(null);
  };

  const handleEditorSave = (
    buffer: ArrayBuffer | Uint8Array,
    target: { kind: EditorKind; realPath: string },
  ) => {
    setEditorStatus("Salvando no NAS...");
    setEditorError(null);
    editorSaveMutation.mutate({
      path: target.realPath,
      buffer,
      contentType: EDITOR_MIME[target.kind],
    });
  };

  return (
    <div className="flex flex-col gap-3">
      <PageHeader
        eyebrow="Arquivos"
        title="Compartilhamentos"
        icon={<FolderOpen className="h-5 w-5" aria-hidden="true" />}
      />

      <div className="flex min-w-0 flex-col gap-3">
        {browserError !== null ? (
          <Alert variant="destructive">
            <AlertDescription>{browserError}</AlertDescription>
          </Alert>
        ) : null}
        {rootsQuery.error !== null ? (
          <ErrorState
            message={`Falha ao carregar raízes: ${errorMessage(rootsQuery.error)}`}
            onRetry={() => {
              void rootsQuery.refetch();
            }}
          />
        ) : rootsQuery.isPending ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
          </div>
        ) : roots.length === 0 && removableDevices.length === 0 ? (
          <EmptyState
            icon={<FolderOpen className="h-5 w-5" aria-hidden="true" />}
            title="Nenhuma raiz configurada"
            description="Configure roots em /etc/nas/files.json."
          />
        ) : !isFolderRestored ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
          </div>
        ) : (
          <ContextMenu
            open={contextMenu !== null}
            onOpenChange={(open) => {
              if (!open) {
                setContextMenu(null);
              }
            }}
          >
            <div
              className="min-w-0"
              onContextMenuCapture={handleFileAreaContextMenu}
            >
              <FileSystem
                key={fileSystemKey}
                items={items}
                title="Arquivos"
                defaultView="columns"
                defaultPath={currentFolder}
                onPathChange={handlePathChange}
                selectedPaths={selectedItems.map((item) => item.path)}
                onSelectionChange={setSelectedItems}
                onMoveItems={handleMoveItems}
                canMoveItem={(item) => !entryIsRoot(item)}
                getFileUrl={getFileUrl}
                loadChildren={loadChildren}
                renderColumnPreview={renderColumnPreview}
                className="h-[calc(100svh-12.5rem)] min-h-[420px] shadow-sm"
              />
            </div>
            <ContextMenuContent
              anchor={contextAnchor}
              side="bottom"
              align="start"
              alignOffset={0}
              sideOffset={4}
              className="w-64"
            >
              {contextMenu !== null ? (
                <>
                  <ContextMenuGroup>
                    <ContextMenuLabel className="flex items-center gap-2 truncate">
                      {contextRemovableDevice !== null ? (
                        <Usb className="h-3.5 w-3.5" aria-hidden="true" />
                      ) : contextSingle?.kind === "folder" ? (
                        <FolderOpen className="h-3.5 w-3.5" aria-hidden="true" />
                      ) : contextSingle !== null ? (
                        <FilePenLine
                          className="h-3.5 w-3.5"
                          aria-hidden="true"
                        />
                      ) : (
                        <FolderOpen className="h-3.5 w-3.5" aria-hidden="true" />
                      )}
                      <span className="truncate">
                        {contextIsEmpty
                          ? currentFolder === ""
                            ? "Arquivos"
                            : currentFolderName
                          : contextSingle !== null
                            ? (contextSingle.name ?? contextSingle.path)
                            : `${contextItems.length} itens selecionados`}
                      </span>
                    </ContextMenuLabel>
                  </ContextMenuGroup>

                  {contextIsEmpty ? (
                    <>
                      <ContextMenuItem
                        onClick={() => {
                          void handleRefreshCurrent();
                        }}
                      >
                        <RefreshCw className="h-4 w-4" aria-hidden="true" />
                        Atualizar
                      </ContextMenuItem>
                      <ContextMenuItem
                        onClick={() => {
                          if (contextCreateFolderPath !== null) {
                            handleCreateFolder(contextCreateFolderPath);
                          }
                        }}
                        disabled={
                          !canWrite ||
                          contextCreateFolderPath === null ||
                          mkdirMutation.isPending
                        }
                      >
                        <FolderPlus className="h-4 w-4" aria-hidden="true" />
                        Nova pasta
                      </ContextMenuItem>
                      {fileClipboard !== null ? (
                        <ContextMenuItem
                          onClick={() => {
                            handlePasteClipboard();
                          }}
                          disabled={
                            !canWrite ||
                            contextPasteRealPath === null ||
                            copyMutation.isPending
                          }
                        >
                          <ClipboardPaste className="h-4 w-4" aria-hidden="true" />
                          Colar
                        </ContextMenuItem>
                      ) : null}
                    </>
                  ) : null}

                  {!contextIsEmpty && contextSingle !== null ? (
                    <ContextMenuItem
                      onClick={() => {
                        handleEntryInfo(contextSingle);
                      }}
                    >
                      <Info className="h-4 w-4" aria-hidden="true" />
                      Informações
                    </ContextMenuItem>
                  ) : null}
                  {!contextIsEmpty &&
                  contextSingle?.kind === "file" &&
                  contextEditorKind !== null ? (
                    <ContextMenuItem
                      onClick={() => {
                        handleEntryEdit(contextSingle);
                      }}
                    >
                      <FilePenLine className="h-4 w-4" aria-hidden="true" />
                      Editar
                    </ContextMenuItem>
                  ) : null}

                  {!contextIsEmpty &&
                  !isRemovableEntry(contextSingle ?? ({} as FileSystemItem)) &&
                  (contextCopyableItems.length > 0 ||
                    contextPasteRealPath !== null ||
                    (contextItems.length === 1 && !entryIsRoot(contextSingle!))) ? (
                    <ContextMenuSeparator />
                  ) : null}
                  {!contextIsEmpty && contextCopyableItems.length > 0 ? (
                    <ContextMenuItem
                      onClick={() => {
                        handleItemsCopyClipboard(contextCopyableItems);
                      }}
                    >
                      <Copy className="h-4 w-4" aria-hidden="true" />
                      Copiar
                    </ContextMenuItem>
                  ) : null}
                  {!contextIsEmpty &&
                  fileClipboard !== null &&
                  contextPasteRealPath !== null &&
                  contextSingle?.kind === "folder" ? (
                    <ContextMenuItem
                      onClick={() => {
                        handlePasteClipboard();
                      }}
                      disabled={
                        !canWrite ||
                        contextPasteRealPath === null ||
                        copyMutation.isPending
                      }
                    >
                      <ClipboardPaste className="h-4 w-4" aria-hidden="true" />
                      Colar
                    </ContextMenuItem>
                  ) : null}
                  {!contextIsEmpty &&
                  contextItems.length === 1 &&
                  contextSingle !== null &&
                  !entryIsRoot(contextSingle) &&
                  !isRemovableEntry(contextSingle) ? (
                    <ContextMenuItem
                      onClick={() => {
                        handleEntryRename(contextSingle);
                      }}
                      disabled={
                        !canWrite ||
                        renameMutation.isPending ||
                        entryIsRoot(contextSingle)
                      }
                    >
                      <Pencil className="h-4 w-4" aria-hidden="true" />
                      Renomear…
                    </ContextMenuItem>
                  ) : null}
                  {!contextIsEmpty &&
                  contextSingle?.kind === "folder" &&
                  !isRemovableEntry(contextSingle) ? (
                    <ContextMenuItem
                      onClick={() => {
                        if (contextCreateFolderPath !== null) {
                          handleCreateFolder(contextCreateFolderPath);
                        }
                      }}
                      disabled={
                        !canWrite ||
                        contextCreateFolderPath === null ||
                        mkdirMutation.isPending
                      }
                    >
                      <FolderPlus className="h-4 w-4" aria-hidden="true" />
                      Nova pasta
                    </ContextMenuItem>
                  ) : null}

                  {!contextIsEmpty &&
                  contextItems.some((item) => entryRealPath(item) !== null) ? (
                    <ContextMenuSeparator />
                  ) : null}
                  {!contextIsEmpty &&
                  contextItems.some((item) => entryRealPath(item) !== null) ? (
                    <ContextMenuItem
                      onClick={() => {
                        handleItemsDownload(contextItems);
                      }}
                    >
                      <Download className="h-4 w-4" aria-hidden="true" />
                      {contextSingle?.kind === "folder"
                        ? "Baixar pasta (ZIP)"
                        : contextSingle !== null
                          ? "Baixar"
                          : `Baixar ${contextItems.length} itens (ZIP)`}
                    </ContextMenuItem>
                  ) : null}
                  {!contextIsEmpty && contextCompressableItems.length > 0 ? (
                    <ContextMenuItem
                      onClick={() => {
                        handleItemsCompress(contextCompressableItems);
                      }}
                      disabled={!canWrite || compressMutation.isPending}
                    >
                      <Archive className="h-4 w-4" aria-hidden="true" />
                      {contextSingle !== null
                        ? "Compactar (ZIP)"
                        : `Compactar ${contextCompressableItems.length} itens (ZIP)`}
                    </ContextMenuItem>
                  ) : null}
                  {!contextIsEmpty && contextExtractableItems.length > 0 ? (
                    <ContextMenuItem
                      onClick={() => {
                        handleItemsExtract(contextExtractableItems);
                      }}
                      disabled={!canWrite || extractMutation.isPending}
                    >
                      <ArchiveRestore
                        className="h-4 w-4"
                        aria-hidden="true"
                      />
                      {contextExtractableItems.length > 1
                        ? `Extrair ${contextExtractableItems.length} arquivos`
                        : "Extrair…"}
                    </ContextMenuItem>
                  ) : null}
                  {!contextIsEmpty && contextSingle !== null && !isRemovableEntry(contextSingle) ? (
                    <ContextMenuItem
                      onClick={() => {
                        handleEntryShare(contextSingle);
                      }}
                      disabled={!canWrite}
                    >
                      <Share2 className="h-4 w-4" aria-hidden="true" />
                      Compartilhar link
                    </ContextMenuItem>
                  ) : null}

                  {!contextIsEmpty &&
                  contextSingle !== null &&
                  !isRemovableEntry(contextSingle) ? (
                    <>
                      <ContextMenuSeparator />
                      <ContextMenuItem
                        onClick={() => {
                          handleEntrySmb(contextSingle);
                        }}
                      >
                        <ExternalLink
                          className="h-4 w-4"
                          aria-hidden="true"
                        />
                        Caminho SMB
                      </ContextMenuItem>
                      <ContextMenuItem
                        onClick={() => {
                          handleEntryCopyPath(contextSingle);
                        }}
                      >
                        <Copy className="h-4 w-4" aria-hidden="true" />
                        Copiar caminho
                      </ContextMenuItem>
                    </>
                  ) : null}

                  {!contextIsEmpty && contextRemovableDevice !== null ? (
                    <>
                      <ContextMenuSeparator />
                      <ContextMenuItem
                        disabled={
                          !canWrite ||
                          (ejectMutation.isPending &&
                            ejectMutation.variables ===
                              contextRemovableDevice)
                        }
                        onClick={() => {
                          ejectMutation.mutate(contextRemovableDevice);
                        }}
                      >
                        {ejectMutation.isPending &&
                        ejectMutation.variables === contextRemovableDevice ? (
                          <Loader2Icon
                            className="h-4 w-4 animate-spin"
                            aria-hidden="true"
                          />
                        ) : (
                          <Unplug className="h-4 w-4" aria-hidden="true" />
                        )}
                        {ejectMutation.isPending &&
                        ejectMutation.variables === contextRemovableDevice
                          ? "Ejetando…"
                          : "Ejetar com segurança"}
                      </ContextMenuItem>
                    </>
                  ) : null}

                  {!contextIsEmpty && contextDeletableItems.length > 0 ? (
                    <>
                      <ContextMenuSeparator />
                      <ContextMenuItem
                        variant="destructive"
                        onClick={() => {
                          handleItemsDelete(contextDeletableItems);
                        }}
                        disabled={!canWrite || deleteMutation.isPending}
                      >
                        <Trash2 className="h-4 w-4" aria-hidden="true" />
                        Mover para a lixeira
                      </ContextMenuItem>
                    </>
                  ) : null}
                </>
              ) : null}
            </ContextMenuContent>
          </ContextMenu>
        )}
      </div>

      <Dialog
        open={editorTarget !== null}
        onOpenChange={(open) => {
          if (!open) {
            setEditorTarget(null);
          }
        }}
      >
        {editorTarget !== null ? (
          <DialogContent
            showCloseButton={false}
            className="flex h-[92vh] w-[min(1500px,96vw)] max-w-none flex-col gap-0 overflow-hidden p-0 sm:max-w-none"
          >
            <DialogHeader className="flex shrink-0 flex-row items-center justify-between gap-3 border-b px-4 py-3">
              <div className="min-w-0">
                <DialogTitle className="truncate text-sm font-medium">
                  Editando {editorTarget.file.name ?? editorTarget.file.path}
                </DialogTitle>
                <DialogDescription className="truncate font-mono text-xs">
                  {editorTarget.realPath}
                </DialogDescription>
              </div>
              <div className="flex shrink-0 items-center gap-2">
                <Badge variant="outline">
                  {editorTarget.kind === "docx"
                    ? "Word"
                    : editorTarget.kind === "xlsx"
                      ? "Excel"
                      : "PDF"}
                </Badge>
                {editorStatus !== null ? (
                  <span className="text-xs text-muted-foreground">
                    {editorStatus}
                  </span>
                ) : null}
                <DialogClose
                  render={
                    <Button variant="outline" size="sm">
                      Fechar
                    </Button>
                  }
                />
              </div>
            </DialogHeader>
            {editorError !== null ? (
              <Alert variant="destructive" className="mx-4 mt-3">
                <AlertDescription>{editorError}</AlertDescription>
              </Alert>
            ) : null}
            <div className="min-h-0 flex-1 overflow-hidden">
              <Suspense
                fallback={
                  <div className="flex h-full items-center justify-center">
                    <Loader2Icon
                      className="h-6 w-6 animate-spin text-muted-foreground"
                      aria-hidden="true"
                    />
                  </div>
                }
              >
                {editorTarget.kind === "pdf" ? (
                  <LazyPDFEditor
                    src={editorTarget.url}
                    fileName={
                      editorTarget.file.name ?? editorTarget.file.path
                    }
                    className="h-full min-h-0"
                    onSave={({ buffer }) => {
                      handleEditorSave(buffer, editorTarget);
                    }}
                  />
                ) : editorTarget.kind === "docx" ? (
                  <LazyDocxEditorPreview
                    src={editorTarget.url}
                    fileName={
                      editorTarget.file.name ?? editorTarget.file.path
                    }
                    className="h-full min-h-0"
                    isDark={isDark}
                    onIsDarkChange={setIsDark}
                    onSave={(buffer) => {
                      handleEditorSave(buffer, editorTarget);
                    }}
                  />
                ) : (
                  <LazyXlsxEditorPreview
                    src={editorTarget.url}
                    fileName={
                      editorTarget.file.name ?? editorTarget.file.path
                    }
                    className="h-full min-h-0"
                    isDark={isDark}
                    onIsDarkChange={setIsDark}
                    onSave={(bytes) => {
                      handleEditorSave(bytes, editorTarget);
                    }}
                  />
                )}
              </Suspense>
            </div>
          </DialogContent>
        ) : null}
      </Dialog>

      <Dialog
        open={infoEntry !== null}
        onOpenChange={(open) => {
          if (!open) {
            setInfoEntry(null);
          }
        }}
      >
        {infoEntry !== null ? (
          <DialogContent className="sm:max-w-lg">
            <DialogHeader>
              <DialogTitle>Informações</DialogTitle>
              <DialogDescription className="truncate font-mono text-xs">
                {infoEntry.name ?? infoEntry.path}
              </DialogDescription>
            </DialogHeader>
            <div className="flex flex-col gap-3 text-sm">
              <div className="flex items-center justify-between gap-3">
                <span className="text-muted-foreground">Nome</span>
                <span className="truncate font-medium text-foreground">
                  {infoEntry.name ?? infoEntry.path}
                </span>
              </div>
              <div className="flex items-center justify-between gap-3">
                <span className="text-muted-foreground">Tipo</span>
                <span className="text-foreground">
                  {infoEntry.kind === "folder" ? "Pasta" : "Arquivo"}
                </span>
              </div>
              {infoEntry.kind === "file" ? (
                <div className="flex items-center justify-between gap-3">
                  <span className="text-muted-foreground">Tamanho</span>
                  <span className="tabular-nums text-foreground">
                    {formatBytes(infoEntry.size ?? 0)}
                  </span>
                </div>
              ) : null}
              {infoEntry.updatedAt !== undefined ? (
                <div className="flex items-center justify-between gap-3">
                  <span className="text-muted-foreground">Modificado</span>
                  <span className="text-foreground">
                    {formatDateTime(
                      Math.floor(
                        new Date(infoEntry.updatedAt).getTime() / 1000,
                      ),
                    )}
                  </span>
                </div>
              ) : null}
              {entryRealPath(infoEntry) !== null ? (
                <div className="flex flex-col gap-1">
                  <span className="text-muted-foreground">Caminho</span>
                  <span className="break-all font-mono text-xs text-foreground">
                    {entryRealPath(infoEntry)}
                  </span>
                </div>
              ) : null}
              {entryRealPath(infoEntry) !== null ? (
                <div className="flex flex-col gap-1">
                  <span className="text-muted-foreground">Caminho SMB</span>
                  <span className="break-all font-mono text-xs text-foreground">
                    {smbUrlFor(entryRealPath(infoEntry) as string) ?? "—"}
                  </span>
                </div>
              ) : null}
            </div>
            <DialogClose
              render={
                <Button variant="outline" size="sm" className="mt-2">
                  Fechar
                </Button>
              }
            />
          </DialogContent>
        ) : null}
      </Dialog>

      <Dialog
        open={destTarget !== null}
        onOpenChange={(open) => {
          if (!open) {
            setDestTarget(null);
          }
        }}
      >
        {destTarget !== null ? (
          <DialogContent className="sm:max-w-lg">
            <DialogHeader>
              <DialogTitle>
                {destTarget.mode === "copy" ? "Copiar para…" : "Mover para…"}
              </DialogTitle>
              <DialogDescription className="truncate">
                {destTarget.items.length === 1
                  ? (destTarget.items[0]?.name ?? destTarget.items[0]?.path)
                  : `${destTarget.items.length} itens selecionados`}
              </DialogDescription>
            </DialogHeader>
            <div className="flex flex-col gap-3">
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setDestPath("");
                  }}
                >
                  Raízes
                </Button>
                {destQuery.data?.parent !== undefined &&
                destQuery.data.parent !== destPath ? (
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      setDestPath(destQuery.data?.parent ?? "");
                    }}
                  >
                    Pasta pai
                  </Button>
                ) : null}
                <span className="truncate font-mono text-xs text-muted-foreground">
                  {destPath === "" ? "/ (raízes)" : destPath}
                </span>
              </div>
              <div className="max-h-64 overflow-auto rounded-md border border-border p-1">
                {destPath === "" ? (
                  roots.length === 0 ? (
                    <p className="p-3 text-sm text-muted-foreground">
                      Nenhuma raiz configurada.
                    </p>
                  ) : (
                    roots.map((root) => (
                      <button
                        key={root.path}
                        type="button"
                        className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent"
                        onClick={() => {
                          setDestPath(root.path);
                        }}
                      >
                        <FolderOpen
                          className="h-4 w-4 text-muted-foreground"
                          aria-hidden="true"
                        />
                        <span className="truncate">
                          {root.label !== "" ? root.label : root.path}
                        </span>
                      </button>
                    ))
                  )
                ) : destQuery.isPending ? (
                  <div className="flex flex-col gap-2 p-2">
                    <Skeleton className="h-6 w-full" />
                    <Skeleton className="h-6 w-full" />
                  </div>
                ) : destQuery.error !== null ? (
                  <p className="p-3 text-sm text-destructive">
                    {errorMessage(destQuery.error)}
                  </p>
                ) : (destQuery.data?.entries ?? []).filter(
                    (entry) => entry.is_dir,
                  ).length === 0 ? (
                  <p className="p-3 text-sm text-muted-foreground">
                    Nenhuma subpasta.
                  </p>
                ) : (
                  (destQuery.data?.entries ?? [])
                    .filter((entry) => entry.is_dir)
                    .map((entry) => (
                      <button
                        key={entry.path}
                        type="button"
                        className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent"
                        onClick={() => {
                          setDestPath(entry.path);
                        }}
                      >
                        <FolderOpen
                          className="h-4 w-4 text-muted-foreground"
                          aria-hidden="true"
                        />
                        <span className="truncate">{entry.name}</span>
                      </button>
                    ))
                )}
              </div>
              <div className="flex justify-end gap-2">
                <DialogClose
                  render={
                    <Button variant="outline" size="sm">
                      Cancelar
                    </Button>
                  }
                />
                <Button
                  size="sm"
                  disabled={
                    destPath === "" ||
                    copyMutation.isPending ||
                    moveMutation.isPending
                  }
                  onClick={() => {
                    if (destTarget === null || destPath === "") {
                      return;
                    }
                    const input = {
                      paths: destTarget.realPaths,
                      dest_dir: destPath,
                      internalPaths: destTarget.items.map((item) => item.path),
                      names: destTarget.items.map(
                        (item) =>
                          item.name ??
                          item.path.replace(/\/+$/, "").split("/").pop() ??
                          "item",
                      ),
                    };
                    if (destTarget.mode === "copy") {
                      copyMutation.mutate(input);
                    } else {
                      moveMutation.mutate(input);
                    }
                  }}
                >
                  {copyMutation.isPending || moveMutation.isPending ? (
                    <Loader2Icon
                      className="h-3.5 w-3.5 animate-spin"
                      aria-hidden="true"
                    />
                  ) : null}
                  {destTarget.mode === "copy" ? "Copiar aqui" : "Mover aqui"}
                </Button>
              </div>
            </div>
          </DialogContent>
        ) : null}
      </Dialog>

      <Dialog
        open={renameDialog !== null}
        onOpenChange={(open) => {
          if (!open && !renameMutation.isPending) {
            setRenameDialog(null);
          }
        }}
      >
        {renameDialog !== null ? (
          <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Renomear</DialogTitle>
              <DialogDescription className="truncate">
                {renameDialog.item.name ?? renameDialog.item.path}
              </DialogDescription>
            </DialogHeader>
            <form
              className="flex flex-col gap-4"
              onSubmit={(event) => {
                event.preventDefault();
                const name = renameDialog.value.trim();
                if (name === "") return;
                const currentName =
                  renameDialog.item.name ??
                  (renameDialog.item.path.replace(/\/+$/, "").split("/").pop() ?? "");
                if (name === currentName) {
                  setRenameDialog(null);
                  return;
                }
                renameMutation.mutate({
                  path: renameDialog.realPath,
                  name,
                  internalPath: renameDialog.item.path,
                });
              }}
            >
              <Input
                value={renameDialog.value}
                onChange={(event) => {
                  const value = event.target.value;
                  setRenameDialog((prev) =>
                    prev === null ? prev : { ...prev, value },
                  );
                }}
                placeholder="Novo nome"
                autoFocus
              />
              <div className="flex justify-end gap-2">
                <DialogClose
                  render={
                    <Button type="button" variant="outline" disabled={renameMutation.isPending}>
                      Cancelar
                    </Button>
                  }
                />
                <Button
                  type="submit"
                  disabled={
                    renameMutation.isPending || renameDialog.value.trim() === ""
                  }
                >
                  {renameMutation.isPending ? (
                    <Loader2Icon className="h-4 w-4 animate-spin" aria-hidden="true" />
                  ) : null}
                  Renomear
                </Button>
              </div>
            </form>
          </DialogContent>
        ) : null}
      </Dialog>

      <Dialog
        open={deleteDialog !== null}
        onOpenChange={(open) => {
          if (!open && !deleteMutation.isPending) {
            setDeleteDialog(null);
          }
        }}
      >
        {deleteDialog !== null ? (
          <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Mover para a lixeira</DialogTitle>
              <DialogDescription>
                {deleteDialog.items.length === 1
                  ? `Tem certeza que deseja mover "${deleteDialog.items[0]?.name ?? deleteDialog.items[0]?.path}" para a lixeira?`
                  : `Tem certeza que deseja mover ${deleteDialog.items.length} itens para a lixeira?`}
              </DialogDescription>
            </DialogHeader>
            <div className="flex justify-end gap-2">
              <DialogClose
                render={
                  <Button type="button" variant="outline" disabled={deleteMutation.isPending}>
                    Cancelar
                  </Button>
                }
              />
              <Button
                variant="destructive"
                disabled={deleteMutation.isPending}
                onClick={() => {
                  deleteMutation.mutate({
                    paths: deleteDialog.realPaths,
                    internalPaths: deleteDialog.items.map((item) => item.path),
                  });
                }}
              >
                {deleteMutation.isPending ? (
                  <Loader2Icon className="h-4 w-4 animate-spin" aria-hidden="true" />
                ) : null}
                Mover para a lixeira
              </Button>
            </div>
          </DialogContent>
        ) : null}
      </Dialog>

      <Dialog
        open={newFolderDialog !== null}
        onOpenChange={(open) => {
          if (!open && !mkdirMutation.isPending) {
            setNewFolderDialog(null);
          }
        }}
      >
        {newFolderDialog !== null ? (
          <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Nova pasta</DialogTitle>
              <DialogDescription>
                Crie uma nova pasta no local selecionado.
              </DialogDescription>
            </DialogHeader>
            <form
              className="flex flex-col gap-4"
              onSubmit={(event) => {
                event.preventDefault();
                const name = newFolderDialog.value.trim();
                if (name === "") return;
                mkdirMutation.mutate({
                  path: newFolderDialog.targetRealPath,
                  name,
                });
              }}
            >
              <Input
                value={newFolderDialog.value}
                onChange={(event) => {
                  const value = event.target.value;
                  setNewFolderDialog((prev) =>
                    prev === null ? prev : { ...prev, value },
                  );
                }}
                placeholder="Nome da pasta"
                autoFocus
              />
              <div className="flex justify-end gap-2">
                <DialogClose
                  render={
                    <Button type="button" variant="outline" disabled={mkdirMutation.isPending}>
                      Cancelar
                    </Button>
                  }
                />
                <Button
                  type="submit"
                  disabled={mkdirMutation.isPending || newFolderDialog.value.trim() === ""}
                >
                  {mkdirMutation.isPending ? (
                    <Loader2Icon className="h-4 w-4 animate-spin" aria-hidden="true" />
                  ) : null}
                  Criar pasta
                </Button>
              </div>
            </form>
          </DialogContent>
        ) : null}
      </Dialog>

      <FilesTransferDialog
        transfer={transfer}
        onClose={() => {
          if (transfer?.status === "running") return;
          setTransfer(null);
        }}
      />
    </div>
  );
}
