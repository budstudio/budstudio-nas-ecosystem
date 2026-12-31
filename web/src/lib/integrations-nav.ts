/**
 * Submenu groups for the "Integrações" sidebar entry.
 * Add new integration types as new groups; CloudSync is the rclone cloud page.
 */
export interface IntegrationNavItem {
  to: string;
  label: string;
  icon: string;
  description: string;
}

export interface IntegrationNavGroup {
  id: string;
  label: string;
  items: IntegrationNavItem[];
}

export const INTEGRATION_BASE_ROUTE = "/integrations";

export const integrationNavGroups: IntegrationNavGroup[] = [
  {
    id: "cloud",
    label: "Nuvem",
    items: [
      {
        to: `${INTEGRATION_BASE_ROUTE}/cloud-sync`,
        label: "CloudSync",
        icon: "folder-sync",
        description: "Sincronização com Google Drive via rclone",
      },
    ],
  },
];
