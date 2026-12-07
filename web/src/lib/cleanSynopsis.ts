/** Remove editorial source/credit lines while preserving actual plot description. */
export function cleanSynopsis(value?: string): string {
  if (!value) return "";
  const lines = value.replace(/\r\n?/g, "\n").split("\n");
  const output = lines.filter(line => !/^\s*(?:credits?|sources?|source\s*url|via|written\s*by|synopsis\s*(?:by|source)|description\s*(?:by|source))\s*[:：-]/i.test(line.trim()));
  return output.join("\n").replace(/\s*\[(?:written by|source|via|credits?)\s*:[^\]]{1,150}\]\s*$/i, "").trim();
}
