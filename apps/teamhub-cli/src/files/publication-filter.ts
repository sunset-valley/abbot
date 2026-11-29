/** Private runtime state and installed dependencies never belong in published folders. */
export const isExcludedPublicationEntry = (name: string): boolean =>
  [".teamhub", ".agents", ".git", "node_modules"].includes(name) ||
  name === ".env" ||
  name.startsWith(".env.");
