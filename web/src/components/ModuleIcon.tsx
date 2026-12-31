import {
  ArrowLeftRight,
  Boxes,
  Cloud,
  FolderOpen,
  FolderSync,
  HardDrive,
  LayoutDashboard,
  Network,
  Settings,
  ShieldCheck,
  UserRound,
  type LucideIcon,
} from "lucide-react";

const ICONS: Record<string, LucideIcon> = {
  dashboard: LayoutDashboard,
  account: UserRound,
  network: Network,
  storage: HardDrive,
  activity: ShieldCheck,
  files: FolderOpen,
  transfers: ArrowLeftRight,
  integrations: Cloud,
  "folder-sync": FolderSync,
  settings: Settings,
};

interface ModuleIconProps {
  name: string;
  className?: string;
}

export function ModuleIcon({ name, className }: ModuleIconProps) {
  const Icon = ICONS[name] ?? Boxes;
  return <Icon className={className} aria-hidden="true" />;
}
