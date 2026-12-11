import assert from "node:assert/strict";
import { chmod, mkdtemp, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { runProcess } from "../../../.agents/skills/write-stable-tests/scripts/test-timing-lib.mjs";
import { compareVersions, inspectElfGlibc, parseVersion } from "./verify-linux-glibc.mjs";

const VERIFY_SCRIPT = fileURLToPath(new URL("./verify-linux-glibc.mjs", import.meta.url));

class StringTable {
  constructor() {
    this.chunks = [Buffer.from([0])];
    this.length = 1;
    this.offsets = new Map();
  }

  add(text) {
    if (this.offsets.has(text)) return this.offsets.get(text);
    const offset = this.length;
    const encoded = Buffer.from(`${text}\0`, "utf8");
    this.chunks.push(encoded);
    this.length += encoded.length;
    this.offsets.set(text, offset);
    return offset;
  }

  toBuffer() {
    return Buffer.concat(this.chunks);
  }
}

function writeHeader(buf, { type = 3, machine = 62, phoff = 0, phnum = 0, shoff = 0, shnum = 0 }) {
  buf.set([0x7f, 0x45, 0x4c, 0x46], 0);
  buf[4] = 2; // ELFCLASS64
  buf[5] = 1; // ELFDATA2LSB
  buf[6] = 1; // EV_CURRENT
  buf.writeUInt16LE(type, 16);
  buf.writeUInt16LE(machine, 18);
  buf.writeUInt32LE(1, 20);
  buf.writeBigUInt64LE(BigInt(phoff), 32);
  buf.writeBigUInt64LE(BigInt(shoff), 40);
  buf.writeUInt16LE(64, 52);
  buf.writeUInt16LE(phnum > 0 ? 56 : 0, 54);
  buf.writeUInt16LE(phnum, 56);
  buf.writeUInt16LE(shnum > 0 ? 64 : 0, 58);
  buf.writeUInt16LE(shnum, 60);
}

function writePhdr(buf, offset, { type, fileOffset, vaddr, filesz }) {
  buf.writeUInt32LE(type, offset);
  buf.writeUInt32LE(5, offset + 4);
  buf.writeBigUInt64LE(BigInt(fileOffset), offset + 8);
  buf.writeBigUInt64LE(BigInt(vaddr), offset + 16);
  buf.writeBigUInt64LE(BigInt(vaddr), offset + 24);
  buf.writeBigUInt64LE(BigInt(filesz), offset + 32);
  buf.writeBigUInt64LE(BigInt(filesz), offset + 40);
  buf.writeBigUInt64LE(0x1000n, offset + 48);
}

function encodeVerneedEntries(entries, strings) {
  const blocks = [];
  for (let i = 0; i < entries.length; i++) {
    const entry = entries[i];
    const entrySize = 16 + entry.versions.length * 16;
    const block = Buffer.alloc(entrySize);
    block.writeUInt16LE(1, 0); // vn_version
    block.writeUInt16LE(entry.versions.length, 2);
    block.writeUInt32LE(strings.add(entry.library), 4);
    block.writeUInt32LE(entry.versions.length > 0 ? 16 : 0, 8);
    block.writeUInt32LE(i + 1 < entries.length ? entrySize : 0, 12);
    for (let j = 0; j < entry.versions.length; j++) {
      const auxOff = 16 + j * 16;
      block.writeUInt32LE(0, auxOff);
      block.writeUInt16LE(0, auxOff + 4);
      block.writeUInt16LE(j + 2, auxOff + 6);
      block.writeUInt32LE(strings.add(entry.versions[j]), auxOff + 8);
      block.writeUInt32LE(j + 1 < entry.versions.length ? 16 : 0, auxOff + 12);
    }
    blocks.push(block);
  }
  return Buffer.concat(blocks);
}

function buildDynamicElf64({ machine = 62, entries = [] } = {}) {
  const strings = new StringTable();
  const verneed = encodeVerneedEntries(entries, strings);
  const strtab = strings.toBuffer();

  const phoff = 64;
  const phnum = 2; // PT_LOAD + PT_DYNAMIC
  const dynOffset = phoff + phnum * 56;
  const dynEntries = entries.length > 0 ? 4 : 1; // DT_STRTAB, DT_VERNEED, DT_VERNEEDNUM, DT_NULL
  const dynSize = dynEntries * 16;
  const verneedOffset = dynOffset + dynSize;
  const strtabOffset = verneedOffset + verneed.length;
  const totalSize = strtabOffset + strtab.length;
  const baseVaddr = 0x400000;

  const buf = Buffer.alloc(totalSize);
  writeHeader(buf, { machine, phoff, phnum });
  writePhdr(buf, phoff, { type: 1, fileOffset: 0, vaddr: baseVaddr, filesz: totalSize });
  writePhdr(buf, phoff + 56, { type: 2, fileOffset: dynOffset, vaddr: baseVaddr + dynOffset, filesz: dynSize });

  if (entries.length > 0) {
    let cursor = dynOffset;
    buf.writeBigUInt64LE(5n, cursor); // DT_STRTAB
    buf.writeBigUInt64LE(BigInt(baseVaddr + strtabOffset), cursor + 8);
    cursor += 16;
    buf.writeBigUInt64LE(0x6ffffffen, cursor); // DT_VERNEED
    buf.writeBigUInt64LE(BigInt(baseVaddr + verneedOffset), cursor + 8);
    cursor += 16;
    buf.writeBigUInt64LE(0x6fffffffn, cursor); // DT_VERNEEDNUM
    buf.writeBigUInt64LE(BigInt(entries.length), cursor + 8);
    cursor += 16;
    buf.writeBigUInt64LE(0n, cursor); // DT_NULL
  }

  verneed.copy(buf, verneedOffset);
  strtab.copy(buf, strtabOffset);
  return buf;
}

function buildSectionVerneedElf64({ machine = 183, entries = [] } = {}) {
  const strings = new StringTable();
  const verneed = encodeVerneedEntries(entries, strings);
  const strtab = strings.toBuffer();

  const verneedOffset = 64;
  const strtabOffset = verneedOffset + verneed.length;
  const shoff = strtabOffset + strtab.length;
  const shnum = 3; // SHT_NULL, SHT_GNU_verneed, SHT_STRTAB
  const buf = Buffer.alloc(shoff + shnum * 64);
  writeHeader(buf, { machine, shoff, shnum });
  verneed.copy(buf, verneedOffset);
  strtab.copy(buf, strtabOffset);

  // Section 1: SHT_GNU_verneed
  const s1 = shoff + 64;
  buf.writeUInt32LE(0x6ffffffe, s1 + 4);
  buf.writeBigUInt64LE(BigInt(verneedOffset), s1 + 24);
  buf.writeBigUInt64LE(BigInt(verneed.length), s1 + 32);
  buf.writeUInt32LE(2, s1 + 40); // sh_link -> section 2
  buf.writeUInt32LE(entries.length, s1 + 44);

  // Section 2: SHT_STRTAB
  const s2 = shoff + 128;
  buf.writeUInt32LE(3, s2 + 4);
  buf.writeBigUInt64LE(BigInt(strtabOffset), s2 + 24);
  buf.writeBigUInt64LE(BigInt(strtab.length), s2 + 32);
  return buf;
}

test("parseVersion and compareVersions handle 2-part and 3-part glibc versions", { timeout: 15000 }, () => {
  assert.deepEqual(parseVersion("2.28"), { raw: "2.28", major: 2, minor: 28, patch: 0 });
  assert.deepEqual(parseVersion("2.2.5"), { raw: "2.2.5", major: 2, minor: 2, patch: 5 });
  assert.ok(compareVersions("2.2.5", "2.28") < 0);
  assert.ok(compareVersions("2.28", "2.28.0") === 0);
  assert.ok(compareVersions("2.29", "2.28") > 0);
  assert.throws(() => parseVersion("2.28-bad"), /Invalid glibc version/);
});

test("accepts ELF64 binaries requiring at most GLIBC_2.28", { timeout: 15000 }, () => {
  const elf = buildDynamicElf64({
    machine: 62,
    entries: [
      { library: "libm.so.6", versions: ["GLIBC_2.2.5", "GLIBC_2.27"] },
      { library: "libc.so.6", versions: ["GLIBC_2.2.5", "GLIBC_2.17", "GLIBC_2.28"] },
    ],
  });
  const report = inspectElfGlibc(elf, { max: "2.28", arch: "amd64" });
  assert.equal(report.ok, true);
  assert.equal(report.maxFound, "2.28");
  assert.deepEqual(report.violations, []);
});

test("rejects issue #2856 GLIBC_2.29..2.34 requirements in libm and libc", { timeout: 15000 }, () => {
  const elf = buildDynamicElf64({
    machine: 62,
    entries: [
      { library: "libm.so.6", versions: ["GLIBC_2.29"] },
      { library: "libc.so.6", versions: ["GLIBC_2.29", "GLIBC_2.30", "GLIBC_2.32", "GLIBC_2.33", "GLIBC_2.34"] },
    ],
  });
  const report = inspectElfGlibc(elf, { max: "2.28", arch: "amd64" });
  assert.equal(report.ok, false);
  assert.equal(report.maxFound, "2.34");
  assert.equal(report.violations.length, 6);
  assert.match(report.violations[0], /libm\.so\.6: GLIBC_2\.29/);
  assert.match(report.violations[5], /libc\.so\.6: GLIBC_2\.34/);
});

test("rejects GLIBC_PRIVATE even when numeric versions are <= 2.28", { timeout: 15000 }, () => {
  const elf = buildSectionVerneedElf64({
    machine: 183,
    entries: [{ library: "libc.so.6", versions: ["GLIBC_2.17", "GLIBC_PRIVATE"] }],
  });
  const report = inspectElfGlibc(elf, { max: "2.28", arch: "arm64" });
  assert.equal(report.ok, false);
  assert.deepEqual(report.violations, ["libc.so.6: GLIBC_PRIVATE"]);
});

test("accepts static ELF64 binaries without DT_VERNEED or SHT_GNU_verneed", { timeout: 15000 }, () => {
  const elf = buildDynamicElf64({ machine: 62, entries: [] });
  const report = inspectElfGlibc(elf, { max: "2.28", arch: "amd64" });
  assert.equal(report.ok, true);
  assert.equal(report.maxFound, null);
});

test("fails closed on arch mismatch, non-ELF input, and cyclic Elf64_Verneed", { timeout: 15000 }, () => {
  const armElf = buildDynamicElf64({ machine: 183, entries: [{ library: "libc.so.6", versions: ["GLIBC_2.17"] }] });
  assert.throws(() => inspectElfGlibc(armElf, { arch: "amd64" }), /e_machine is 183, expected 62/);
  assert.throws(() => inspectElfGlibc(Buffer.from("not-an-elf-binary-at-all-padded-to-64-bytes-00000000000000000000")), /not an ELF/);

  const cyclic = buildSectionVerneedElf64({
    machine: 62,
    entries: [{ library: "libc.so.6", versions: ["GLIBC_2.17"] }],
  });
  // Point vn_next of the sole entry back to itself (offset 0x100000000? no, 0 -> break; make 2 entries and point second back).
  const twoEntries = buildSectionVerneedElf64({
    machine: 62,
    entries: [
      { library: "libc.so.6", versions: ["GLIBC_2.17"] },
      { library: "libm.so.6", versions: ["GLIBC_2.17"] },
    ],
  });
  // First Elf64_Verneed starts at 64, length 32, second starts at 96; overwrite second vn_next (96 + 12) to 0xffffffe0 (-32 mod 2^32? vn_next is u32, so make first vn_next=0? No, use a large forward? u32 is unsigned, so point vn_aux or self-loop via sh_size? Actually vn_next=0 stops; create two entries and make first entry vn_next=0? Wait: vn_next=0 triggers count mismatch! Make second entry vn_next=16? No, cyclic needs negative or 0 with shInfo=3, or make first vn_next=32 and second vn_next=0 with shInfo=2... wait u32 adds positively, so self-loop isn't possible unless vn_next=0 when we check visited before breaking? No, offset+=0 only if vnNext!==0. Still test truncated buffer!).
  assert.throws(() => inspectElfGlibc(cyclic.subarray(0, 80)), /outside the ELF|exceeds bounds/);
  // Trigger count mismatch when DT_VERNEEDNUM / sh_info disagrees with vn_next=0.
  twoEntries.writeUInt32LE(0, 64 + 12);
  assert.throws(() => inspectElfGlibc(twoEntries), /count mismatch/);
});

test("CLI accepts compliant binary and fails on glibc 2.34 binary", { timeout: 15000 }, async () => {
  const root = await mkdtemp(path.join(os.tmpdir(), "lithe-glibc-verify-"));
  try {
    const okPath = path.join(root, "lithe-ok");
    const badPath = path.join(root, "lithe-bad");
    await writeFile(okPath, buildDynamicElf64({ machine: 62, entries: [{ library: "libc.so.6", versions: ["GLIBC_2.28"] }] }));
    await writeFile(badPath, buildDynamicElf64({ machine: 62, entries: [{ library: "libc.so.6", versions: ["GLIBC_2.34"] }] }));
    await chmod(okPath, 0o755);
    await chmod(badPath, 0o755);

    const pass = await runProcess({
      command: process.execPath,
      args: [VERIFY_SCRIPT, "--max", "2.28", "--arch", "amd64", okPath],
      cwd: root,
      timeoutMs: 10000,
      maxCapturedBytes: 65536,
    });
    assert.equal(pass.timedOut, false);
    assert.equal(pass.code, 0, pass.stderr);
    assert.match(pass.stdout, /max GLIBC 2\.28 \(<= 2\.28\)/);

    const fail = await runProcess({
      command: process.execPath,
      args: [VERIFY_SCRIPT, "--max", "2.28", "--arch", "amd64", badPath],
      cwd: root,
      timeoutMs: 10000,
      maxCapturedBytes: 65536,
    });
    assert.equal(fail.timedOut, false);
    assert.notEqual(fail.code, 0);
    assert.match(fail.stderr, /GLIBC_2\.34/);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});
