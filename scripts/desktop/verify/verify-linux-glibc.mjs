#!/usr/bin/env node
// Verifies that Linux ELF64 executables/shared objects do not depend on glibc symbol versions
// newer than the target baseline (default 2.28) or on GLIBC_PRIVATE.
//
// Usage: node scripts/desktop/verify/verify-linux-glibc.mjs [--max <major.minor[.patch]>] [--arch amd64|arm64] <binary>...
import { readFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const DEFAULT_MAX_GLIBC = "2.28";

const ARCH_MACHINES = Object.freeze({
  amd64: 62, // EM_X86_64
  arm64: 183, // EM_AARCH64
});

const EI_CLASS = 4;
const EI_DATA = 5;
const ELFCLASS64 = 2;
const ELFDATA2LSB = 1;
const ET_EXEC = 2;
const ET_DYN = 3;
const PN_XNUM = 0xffff;

const PT_LOAD = 1;
const PT_DYNAMIC = 2;

const DT_NULL = 0n;
const DT_STRTAB = 5n;
const DT_VERNEED = 0x6ffffffen;
const DT_VERNEEDNUM = 0x6fffffffn;

const SHT_STRTAB = 3;
const SHT_GNU_VERNEED = 0x6ffffffe;

const ELF64_HEADER_BYTES = 64;
const ELF64_PHDR_BYTES = 56;
const ELF64_SHDR_BYTES = 64;
const ELF64_DYN_BYTES = 16;
const ELF64_VERNEED_BYTES = 16;
const ELF64_VERNAUX_BYTES = 16;

export function parseVersion(raw) {
  if (typeof raw !== "string") {
    throw new Error(`Invalid glibc version: ${String(raw)}`);
  }
  const match = /^(\d+)\.(\d+)(?:\.(\d+))?$/.exec(raw.trim());
  if (!match) {
    throw new Error(`Invalid glibc version "${raw}"; expected <major>.<minor>[.<patch>]`);
  }
  return Object.freeze({
    raw: raw.trim(),
    major: Number(match[1]),
    minor: Number(match[2]),
    patch: match[3] === undefined ? 0 : Number(match[3]),
  });
}

export function compareVersions(a, b) {
  const va = typeof a === "string" ? parseVersion(a) : a;
  const vb = typeof b === "string" ? parseVersion(b) : b;
  if (va.major !== vb.major) return va.major - vb.major;
  if (va.minor !== vb.minor) return va.minor - vb.minor;
  return va.patch - vb.patch;
}

function within(buffer, offset, length, what) {
  if (!Number.isSafeInteger(offset) || !Number.isSafeInteger(length) || offset < 0 || length < 0 || offset > buffer.length || length > buffer.length - offset) {
    throw new Error(`${what} lies outside the ELF file`);
  }
  return offset;
}

function u64(buffer, offset, what) {
  const value = buffer.readBigUInt64LE(within(buffer, offset, 8, what));
  if (value > BigInt(Number.MAX_SAFE_INTEGER)) {
    throw new Error(`${what} exceeds safe integer range`);
  }
  return Number(value);
}

function vaddrToFileOffset(segments, vaddr, what) {
  const target = BigInt(vaddr);
  for (const seg of segments) {
    if (seg.type !== PT_LOAD) continue;
    if (target >= seg.vaddr && target < seg.vaddr + seg.filesz) {
      const delta = target - seg.vaddr;
      const fileOffset = seg.offset + delta;
      if (fileOffset > BigInt(Number.MAX_SAFE_INTEGER)) {
        throw new Error(`${what} file offset exceeds safe integer range`);
      }
      return Number(fileOffset);
    }
  }
  throw new Error(`${what} virtual address 0x${target.toString(16)} is not covered by any PT_LOAD segment`);
}

function readCString(buffer, baseOffset, relOffset, maxEnd, what) {
  const start = baseOffset + relOffset;
  if (!Number.isSafeInteger(start) || start < baseOffset || start >= maxEnd || start >= buffer.length) {
    throw new Error(`${what} string offset ${relOffset} is out of bounds`);
  }
  const endLimit = Math.min(maxEnd, buffer.length);
  const nul = buffer.indexOf(0, start);
  if (nul === -1 || nul >= endLimit) {
    throw new Error(`${what} string at offset ${start} is unterminated`);
  }
  return buffer.subarray(start, nul).toString("utf8");
}

function readSectionCount(buffer, shoff, shentsize, shnum) {
  if (shnum !== 0 || shoff === 0) return shnum;
  // ELF extended section count lives in section 0's sh_size when e_shnum == 0 and e_shoff != 0.
  within(buffer, shoff, shentsize, "section header 0");
  return u64(buffer, shoff + 32, "section header 0 sh_size");
}

function readProgramHeaders(buffer) {
  const ePhoff = u64(buffer, 32, "e_phoff");
  const ePhentsize = buffer.readUInt16LE(54);
  let ePhnum = buffer.readUInt16LE(56);
  if (ePhnum === PN_XNUM) {
    const eShoff = u64(buffer, 40, "e_shoff");
    const eShentsize = buffer.readUInt16LE(58);
    if (eShoff === 0 || eShentsize < ELF64_SHDR_BYTES) {
      throw new Error("ELF uses PN_XNUM without a valid section header table");
    }
    within(buffer, eShoff, ELF64_SHDR_BYTES, "section header 0");
    ePhnum = buffer.readUInt32LE(eShoff + 44);
  }
  if (ePhnum === 0) {
    return [];
  }
  if (ePhentsize < ELF64_PHDR_BYTES) {
    throw new Error(`Invalid ELF64 program header entry size ${ePhentsize}`);
  }
  within(buffer, ePhoff, ePhnum * ePhentsize, "program header table");
  const segments = [];
  for (let i = 0; i < ePhnum; i++) {
    const off = ePhoff + i * ePhentsize;
    segments.push({
      type: buffer.readUInt32LE(off),
      offset: buffer.readBigUInt64LE(off + 8),
      vaddr: buffer.readBigUInt64LE(off + 16),
      filesz: buffer.readBigUInt64LE(off + 32),
    });
  }
  return segments;
}

function readVerneedFromDynamic(buffer, segments) {
  const dynamicSeg = segments.find((seg) => seg.type === PT_DYNAMIC);
  if (!dynamicSeg) return null;
  if (dynamicSeg.offset > BigInt(Number.MAX_SAFE_INTEGER) || dynamicSeg.filesz > BigInt(Number.MAX_SAFE_INTEGER)) {
    throw new Error("PT_DYNAMIC segment exceeds safe integer range");
  }
  const dynOffset = Number(dynamicSeg.offset);
  const dynSize = Number(dynamicSeg.filesz);
  within(buffer, dynOffset, dynSize, "PT_DYNAMIC segment");

  let strtabVaddr = null;
  let verneedVaddr = null;
  let verneedNum = null;
  const count = Math.floor(dynSize / ELF64_DYN_BYTES);
  for (let i = 0; i < count; i++) {
    const entryOff = dynOffset + i * ELF64_DYN_BYTES;
    const tag = buffer.readBigUInt64LE(entryOff);
    if (tag === DT_NULL) break;
    const val = buffer.readBigUInt64LE(entryOff + 8);
    if (tag === DT_STRTAB) strtabVaddr = val;
    else if (tag === DT_VERNEED) verneedVaddr = val;
    else if (tag === DT_VERNEEDNUM) verneedNum = val;
  }

  if (verneedVaddr === null) return null;
  if (strtabVaddr === null) {
    throw new Error("ELF has DT_VERNEED without DT_STRTAB");
  }
  if (verneedNum !== null && verneedNum > BigInt(Number.MAX_SAFE_INTEGER)) {
    throw new Error("DT_VERNEEDNUM exceeds safe integer range");
  }
  return {
    verneedOffset: vaddrToFileOffset(segments, verneedVaddr, "DT_VERNEED"),
    verneedCount: verneedNum === null ? null : Number(verneedNum),
    strtabOffset: vaddrToFileOffset(segments, strtabVaddr, "DT_STRTAB"),
    strtabEnd: buffer.length,
  };
}

function readVerneedFromSections(buffer) {
  const eShoff = u64(buffer, 40, "e_shoff");
  const eShentsize = buffer.readUInt16LE(58);
  const rawShnum = buffer.readUInt16LE(60);
  if (eShoff === 0) return null;
  if (eShentsize < ELF64_SHDR_BYTES) {
    throw new Error(`Invalid ELF64 section header entry size ${eShentsize}`);
  }
  const eShnum = readSectionCount(buffer, eShoff, eShentsize, rawShnum);
  if (eShnum === 0) return null;
  within(buffer, eShoff, eShnum * eShentsize, "section header table");

  for (let i = 0; i < eShnum; i++) {
    const off = eShoff + i * eShentsize;
    const shType = buffer.readUInt32LE(off + 4);
    if (shType !== SHT_GNU_VERNEED) continue;
    const verneedOffset = u64(buffer, off + 24, "SHT_GNU_verneed sh_offset");
    const verneedSize = u64(buffer, off + 32, "SHT_GNU_verneed sh_size");
    const shLink = buffer.readUInt32LE(off + 40);
    const shInfo = buffer.readUInt32LE(off + 44);
    if (shLink >= eShnum) {
      throw new Error(`SHT_GNU_verneed sh_link ${shLink} is out of range`);
    }
    const strOff = eShoff + shLink * eShentsize;
    const strType = buffer.readUInt32LE(strOff + 4);
    if (strType !== SHT_STRTAB) {
      throw new Error(`SHT_GNU_verneed linked section ${shLink} has type ${strType}, expected SHT_STRTAB`);
    }
    const strtabOffset = u64(buffer, strOff + 24, "linked SHT_STRTAB sh_offset");
    const strtabSize = u64(buffer, strOff + 32, "linked SHT_STRTAB sh_size");
    within(buffer, strtabOffset, strtabSize, "linked SHT_STRTAB");
    within(buffer, verneedOffset, verneedSize, "SHT_GNU_verneed");
    return {
      verneedOffset,
      verneedEnd: verneedOffset + verneedSize,
      verneedCount: shInfo > 0 ? shInfo : null,
      strtabOffset,
      strtabEnd: strtabOffset + strtabSize,
    };
  }
  return null;
}

function walkVerneed(buffer, spec) {
  const { verneedOffset, verneedCount, strtabOffset, strtabEnd } = spec;
  const verneedEnd = spec.verneedEnd ?? buffer.length;
  const requirements = [];
  const visitedNeed = new Set();
  const visitedAux = new Set();

  let offset = verneedOffset;
  let seen = 0;
  while (true) {
    if (visitedNeed.has(offset)) {
      throw new Error(`Cycle detected in Elf64_Verneed at offset ${offset}`);
    }
    visitedNeed.add(offset);
    if (offset + ELF64_VERNEED_BYTES > verneedEnd) {
      throw new Error(`Elf64_Verneed at offset ${offset} exceeds bounds`);
    }
    within(buffer, offset, ELF64_VERNEED_BYTES, "Elf64_Verneed");
    const vnCnt = buffer.readUInt16LE(offset + 2);
    const vnFile = buffer.readUInt32LE(offset + 4);
    const vnAux = buffer.readUInt32LE(offset + 8);
    const vnNext = buffer.readUInt32LE(offset + 12);
    const library = readCString(buffer, strtabOffset, vnFile, strtabEnd, "vn_file");

    if (vnCnt > 0) {
      if (vnAux < ELF64_VERNEED_BYTES) {
        throw new Error(`Invalid vn_aux offset ${vnAux} at Elf64_Verneed ${offset}`);
      }
      let auxOffset = offset + vnAux;
      for (let j = 0; j < vnCnt; j++) {
        if (visitedAux.has(auxOffset)) {
          throw new Error(`Cycle detected in Elf64_Vernaux at offset ${auxOffset}`);
        }
        visitedAux.add(auxOffset);
        if (auxOffset + ELF64_VERNAUX_BYTES > verneedEnd) {
          throw new Error(`Elf64_Vernaux at offset ${auxOffset} exceeds bounds`);
        }
        within(buffer, auxOffset, ELF64_VERNAUX_BYTES, "Elf64_Vernaux");
        const vnaName = buffer.readUInt32LE(auxOffset + 8);
        const vnaNext = buffer.readUInt32LE(auxOffset + 12);
        const versionName = readCString(buffer, strtabOffset, vnaName, strtabEnd, "vna_name");
        requirements.push({ library, version: versionName });
        if (j + 1 < vnCnt) {
          if (vnaNext === 0) {
            throw new Error(`Truncated Elf64_Vernaux list for ${library}: expected ${vnCnt} entries, got ${j + 1}`);
          }
          auxOffset += vnaNext;
        }
      }
    }

    seen += 1;
    if (vnNext === 0) {
      if (verneedCount !== null && seen !== verneedCount) {
        throw new Error(`Elf64_Verneed count mismatch: expected ${verneedCount}, walked ${seen}`);
      }
      break;
    }
    if (verneedCount !== null && seen >= verneedCount) {
      throw new Error(`Elf64_Verneed list exceeded expected count ${verneedCount}`);
    }
    offset += vnNext;
  }
  return requirements;
}

export function inspectElfGlibc(buffer, options = {}) {
  if (!Buffer.isBuffer(buffer) || buffer.length < ELF64_HEADER_BYTES) {
    throw new Error("File is smaller than an ELF64 header");
  }
  if (buffer[0] !== 0x7f || buffer[1] !== 0x45 || buffer[2] !== 0x4c || buffer[3] !== 0x46) {
    throw new Error("File is not an ELF binary");
  }
  if (buffer[EI_CLASS] !== ELFCLASS64) {
    throw new Error(`Unsupported ELF class ${buffer[EI_CLASS]} (expected ELF64)`);
  }
  if (buffer[EI_DATA] !== ELFDATA2LSB) {
    throw new Error(`Unsupported ELF endianness ${buffer[EI_DATA]} (expected little-endian)`);
  }
  const eType = buffer.readUInt16LE(16);
  if (eType !== ET_EXEC && eType !== ET_DYN) {
    throw new Error(`Unsupported ELF type ${eType} (expected ET_EXEC or ET_DYN)`);
  }
  const eMachine = buffer.readUInt16LE(18);
  if (options.arch !== undefined) {
    const expectedMachine = ARCH_MACHINES[options.arch];
    if (expectedMachine === undefined) {
      throw new Error(`Unsupported architecture "${options.arch}"; expected amd64 or arm64`);
    }
    if (eMachine !== expectedMachine) {
      throw new Error(`ELF e_machine is ${eMachine}, expected ${expectedMachine} for ${options.arch}`);
    }
  }

  const maxParsed = parseVersion(options.max ?? DEFAULT_MAX_GLIBC);
  const segments = readProgramHeaders(buffer);
  const spec = readVerneedFromDynamic(buffer, segments) ?? readVerneedFromSections(buffer);
  const requirements = spec === null ? [] : walkVerneed(buffer, spec);

  const glibcVersions = [];
  const violations = [];
  let maxFound = null;

  for (const req of requirements) {
    if (req.version === "GLIBC_PRIVATE") {
      violations.push(`${req.library}: ${req.version}`);
      continue;
    }
    const match = /^GLIBC_(\d+\.\d+(?:\.\d+)?)$/.exec(req.version);
    if (!match) continue;
    const parsed = parseVersion(match[1]);
    glibcVersions.push({ library: req.library, version: req.version, parsed });
    if (maxFound === null || compareVersions(parsed, maxFound) > 0) {
      maxFound = parsed;
    }
    if (compareVersions(parsed, maxParsed) > 0) {
      violations.push(`${req.library}: ${req.version} (> ${maxParsed.raw})`);
    }
  }

  return {
    machine: eMachine,
    maxAllowed: maxParsed.raw,
    maxFound: maxFound === null ? null : maxFound.raw,
    glibcVersions,
    violations,
    ok: violations.length === 0,
  };
}

export async function verifyLinuxGlibc(files, options = {}) {
  if (!Array.isArray(files) || files.length === 0) {
    throw new Error("Specify at least one ELF binary to check");
  }
  const maxParsed = parseVersion(options.max ?? DEFAULT_MAX_GLIBC);
  const results = [];
  const failures = [];

  for (const file of files) {
    try {
      const bytes = await readFile(file);
      const report = inspectElfGlibc(bytes, { max: maxParsed.raw, arch: options.arch });
      results.push({ file, ...report });
      if (!report.ok) {
        failures.push(`${file} requires disallowed glibc symbols (max ${maxParsed.raw}): ${report.violations.join(", ")}`);
      }
    } catch (error) {
      failures.push(`${file}: ${error.message}`);
    }
  }

  if (failures.length > 0) {
    const err = new Error(failures.join("\n"));
    err.results = results;
    throw err;
  }
  return results;
}

function parseArgs(argv) {
  let max = DEFAULT_MAX_GLIBC;
  let arch;
  const files = [];
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--max") {
      if (i + 1 >= argv.length) throw new Error("--max requires a glibc version");
      max = argv[++i];
    } else if (arg.startsWith("--max=")) {
      max = arg.slice("--max=".length);
    } else if (arg === "--arch") {
      if (i + 1 >= argv.length) throw new Error("--arch requires amd64 or arm64");
      arch = argv[++i];
    } else if (arg.startsWith("--arch=")) {
      arch = arg.slice("--arch=".length);
    } else if (arg === "-h" || arg === "--help") {
      return { help: true };
    } else if (arg.startsWith("-")) {
      throw new Error(`Unknown option: ${arg}`);
    } else {
      files.push(arg);
    }
  }
  return { help: false, max, arch, files };
}

async function main() {
  const parsed = parseArgs(process.argv.slice(2));
  if (parsed.help) {
    console.log("Usage: verify-linux-glibc.mjs [--max <version>] [--arch amd64|arm64] <binary>...");
    return;
  }
  const results = await verifyLinuxGlibc(parsed.files, { max: parsed.max, arch: parsed.arch });
  for (const item of results) {
    if (item.maxFound === null) {
      console.log(`Verified ${item.file}: no GLIBC version requirements (<= ${item.maxAllowed})`);
    } else {
      console.log(`Verified ${item.file}: max GLIBC ${item.maxFound} (<= ${item.maxAllowed})`);
    }
  }
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch((error) => {
    console.error(error.message);
    process.exitCode = 1;
  });
}
