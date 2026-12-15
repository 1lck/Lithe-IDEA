import { spawnSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

// Windows PowerShell's .NET Framework FileStream accepts a security descriptor at
// creation. Check it on the exclusive handle before copying any bytes from stdin.
const createPrivate = `
$ErrorActionPreference = 'Stop'
$sid = [Security.Principal.WindowsIdentity]::GetCurrent().User
$acl = [Security.AccessControl.FileSecurity]::new()
$acl.SetOwner($sid)
$acl.SetAccessRuleProtection($true, $false)
$acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new($sid, 'FullControl', 'Allow'))
$file = [IO.FileStream]::new($env:LITHE_STATE_FILE, [IO.FileMode]::CreateNew,
    [Security.AccessControl.FileSystemRights]::FullControl, [IO.FileShare]::None,
    4096, [IO.FileOptions]::None, $acl)
try {
    $actual = $file.GetAccessControl()
    $sections = [Security.AccessControl.AccessControlSections]'Owner,Access'
    if (!$actual.AreAccessRulesProtected -or
        $actual.GetSecurityDescriptorSddlForm($sections) -cne $acl.GetSecurityDescriptorSddlForm($sections)) {
        throw 'Cannot confirm owner-only sandbox state'
    }
    [Console]::OpenStandardInput().CopyTo($file)
} finally {
    $file.Dispose()
}`;

export function writePrivateState(destination, contents) {
    const temp = `${destination}.${randomUUID()}`;
    try {
        if (process.platform === 'win32') {
            const shell = path.join(process.env.SystemRoot, 'System32/WindowsPowerShell/v1.0/powershell.exe');
            const result = spawnSync(shell, ['-NoProfile', '-NonInteractive', '-Command', createPrivate], {
                env: { ...process.env, LITHE_STATE_FILE: temp }, input: contents, windowsHide: true, timeout: 15_000,
            });
            if (result.error || result.status !== 0) throw new Error('Cannot create private Windows sandbox state');
        } else {
            fs.writeFileSync(temp, contents, { flag: 'wx', mode: 0o600 });
        }
        fs.renameSync(temp, destination);
    } finally {
        fs.rmSync(temp, { force: true });
    }
}
