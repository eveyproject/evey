import { Directory } from "expo-file-system";

/**
 * Writes the diagnostic into the folder the administrator picks, where a mail
 * or a browser can attach it. False when the picker was closed without a choice.
 */
export async function saveDiagnosticFile(filename: string, text: string): Promise<boolean> {
  let folder: Directory;
  try {
    folder = await Directory.pickDirectoryAsync();
  } catch (err) {
    if (/cancel/iu.test(String(err))) return false;
    throw err;
  }
  await folder.createFile(filename, "application/json").write(text);
  return true;
}
