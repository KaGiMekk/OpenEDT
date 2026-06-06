const requiredBOMColumns = ["part_number", "name", "quantity"];
const supportedBOMDelimiters = [",", "\t", ";"];

export type GeneratedImportManifest = {
  schema_version: "openedt.import_manifest.v1";
  parser: {
    name: "csv_bom";
    version: "0.1.0";
  };
  source_artifacts: GeneratedSourceArtifact[];
  units: Record<string, string>;
  nodes: GeneratedManifestNode[];
  edges: GeneratedManifestEdge[];
  warnings: GeneratedManifestWarning[];
};

type GeneratedSourceArtifact = {
  file_name: string;
  sha256: string;
};

type GeneratedManifestNode = {
  external_key: string;
  node_type: "assembly" | "part_revision";
  title: string;
  status: string;
  properties: Record<string, string>;
};

type GeneratedManifestEdge = {
  edge_type: "CONTAINS";
  src_external_key: string;
  dst_external_key: string;
  confidence: number;
  properties: {
    quantity: number;
    unit: string;
    item_number: string;
  };
};

type GeneratedManifestWarning = {
  code: string;
  message: string;
};

type BOMRow = Record<string, string | null>;

type ParsedBOMCSV = {
  headers: string[];
  rows: BOMRow[];
};

export async function buildCSVBOMImportManifest(file: File): Promise<GeneratedImportManifest> {
  const buffer = await file.arrayBuffer();
  const sha256 = await sha256Bytes(buffer);
  const text = new TextDecoder("utf-8").decode(buffer);
  return csvBOMManifestFromText(text, file.name || "bom.csv", sha256);
}

async function csvBOMManifestFromText(text: string, fileName: string, sourceSHA256: string): Promise<GeneratedImportManifest> {
  const parsed = parseBOMCSV(text);
  const headerSet = new Set(parsed.headers);
  const missing = requiredBOMColumns.filter((column) => !headerSet.has(column));
  const warnings: GeneratedManifestWarning[] = [];
  if (missing.length) {
    warnings.push({
      code: "MISSING_REQUIRED_COLUMNS",
      message: `Missing BOM columns: ${missing.join(", ")}`
    });
  }

  const sourceName = fileName.trim() || "bom.csv";
  const stem = fileStem(sourceName);
  const assemblyKey = `${stem.toUpperCase().replaceAll(" ", "-")}-ASM`;
  const rowHashes = await Promise.all(parsed.rows.map((row) => sha256Text(sortedRowJSON(row))));
  const nodes: GeneratedManifestNode[] = [
    {
      external_key: assemblyKey,
      node_type: "assembly",
      title: titleFromStem(stem),
      status: "draft",
      properties: { source: "csv_bom" }
    }
  ];
  const edges: GeneratedManifestEdge[] = [];
  const seenParts = new Set<string>();

  parsed.rows.forEach((row, index) => {
    const partNumber = clean(row.part_number) || `ROW-${String(index + 1).padStart(4, "0")}`;
    const name = clean(row.name) || partNumber;
    if (!seenParts.has(partNumber)) {
      nodes.push({
        external_key: partNumber,
        node_type: "part_revision",
        title: name,
        status: "concept",
        properties: {
          part_number: partNumber,
          revision: clean(row.revision),
          mpn: clean(row.mpn),
          supplier: clean(row.supplier),
          material: clean(row.material),
          unit_cost: clean(row.cost),
          currency: clean(row.currency),
          row_hash: rowHashes[index]
        }
      });
      seenParts.add(partNumber);
    }

    edges.push({
      edge_type: "CONTAINS",
      src_external_key: assemblyKey,
      dst_external_key: partNumber,
      confidence: 1.0,
      properties: {
        quantity: parseNumber(row.quantity),
        unit: clean(row.unit) || "each",
        item_number: clean(row.item_number)
      }
    });

    if (!clean(row.mpn)) {
      warnings.push({
        code: "MISSING_MPN",
        message: `Row ${index + 1} has no manufacturer part number.`
      });
    }
  });

  return {
    schema_version: "openedt.import_manifest.v1",
    parser: { name: "csv_bom", version: "0.1.0" },
    source_artifacts: [{ file_name: sourceName, sha256: sourceSHA256 }],
    units: { quantity: "each" },
    nodes,
    edges,
    warnings
  };
}

function parseBOMCSV(text: string): ParsedBOMCSV {
  const normalizedText = text.replace(/^\uFEFF/, "");
  const delimiter = detectDelimiter(normalizedText);
  const records = parseDelimitedRecords(normalizedText, delimiter);
  const [headers = [], ...body] = records;
  return {
    headers,
    rows: body.map((record) => rowFromRecord(headers, record))
  };
}

function detectDelimiter(text: string) {
  const sample = text.slice(0, 4096);
  let bestDelimiter = supportedBOMDelimiters[0];
  let bestCount = -1;
  for (const delimiter of supportedBOMDelimiters) {
    const count = countDelimiter(sample, delimiter);
    if (count > bestCount) {
      bestDelimiter = delimiter;
      bestCount = count;
    }
  }
  return bestDelimiter;
}

function countDelimiter(text: string, delimiter: string) {
  let count = 0;
  let inQuotes = false;
  for (let index = 0; index < text.length; index += 1) {
    const char = text[index];
    if (char === '"') {
      if (inQuotes && text[index + 1] === '"') {
        index += 1;
      } else {
        inQuotes = !inQuotes;
      }
    } else if (!inQuotes && char === delimiter) {
      count += 1;
    }
  }
  return count;
}

function parseDelimitedRecords(text: string, delimiter: string) {
  const records: string[][] = [];
  let record: string[] = [];
  let field = "";
  let inQuotes = false;

  const pushField = () => {
    record.push(field);
    field = "";
  };
  const pushRecord = () => {
    pushField();
    if (record.some((value) => value.length > 0)) {
      records.push(record);
    }
    record = [];
  };

  for (let index = 0; index < text.length; index += 1) {
    const char = text[index];
    if (char === '"') {
      if (inQuotes && text[index + 1] === '"') {
        field += '"';
        index += 1;
      } else {
        inQuotes = !inQuotes;
      }
      continue;
    }
    if (!inQuotes && char === delimiter) {
      pushField();
      continue;
    }
    if (!inQuotes && (char === "\n" || char === "\r")) {
      pushRecord();
      if (char === "\r" && text[index + 1] === "\n") {
        index += 1;
      }
      continue;
    }
    field += char;
  }

  if (field.length || record.length) {
    pushRecord();
  }
  return records;
}

function rowFromRecord(headers: string[], record: string[]): BOMRow {
  const row: BOMRow = {};
  headers.forEach((header, index) => {
    row[header] = record[index] ?? null;
  });
  return row;
}

function clean(value: string | null | undefined) {
  return value?.trim() ?? "";
}

function parseNumber(value: string | null | undefined) {
  const parsed = Number(clean(value));
  return Number.isFinite(parsed) ? parsed : 0;
}

function fileStem(fileName: string) {
  const baseName = fileName.split(/[\\/]/).pop() || "bom.csv";
  return baseName.replace(/\.[^/.]+$/, "") || baseName;
}

function titleFromStem(stem: string) {
  return stem
    .replaceAll("_", " ")
    .toLowerCase()
    .replace(/\b[a-z]/g, (char) => char.toUpperCase());
}

function sortedRowJSON(row: BOMRow) {
  const entries = Object.keys(row)
    .sort()
    .map((key) => `${JSON.stringify(key)}: ${row[key] === null ? "null" : JSON.stringify(row[key])}`);
  return `{${entries.join(", ")}}`;
}

async function sha256Text(value: string) {
  return sha256Bytes(new TextEncoder().encode(value));
}

async function sha256Bytes(value: BufferSource) {
  if (!globalThis.crypto?.subtle) {
    throw new Error("Browser crypto is required to hash CSV BOM imports.");
  }
  const digest = await globalThis.crypto.subtle.digest("SHA-256", value);
  return Array.from(new Uint8Array(digest))
    .map((byte) => byte.toString(16).padStart(2, "0"))
    .join("");
}
