import json
import subprocess
import sys
from pathlib import Path

manifest = json.loads(Path(sys.argv[2]).read_bytes())
capabilities = {name: [0] for name in ('ui', 'nativeUI', 'backend', 'pluginFunctions')}


def validate(command='plugins.declarative.validate', **extra):
    payload = {'manifest': manifest, 'hostCapabilities': capabilities, **extra}
    request = json.dumps({'command': command, 'payload': payload})
    response = json.loads(subprocess.check_output([sys.argv[1], request], timeout=10))
    if not response['ok']:
        raise ValueError(response)
    return response['data']


result = validate()
if result['status'] != 'ok' or result['plugin']['ui']['toolWindows'][0]['nativeView'] != manifest['ui']['toolWindows'][0]['nativeView']:
    raise ValueError(result)
review = validate('plugins.marketplace.installReview', expectedID='dev.lithe.github',
                  expectedVersion='0.1.2')['review']
view = manifest['ui']['toolWindows'][0]['nativeView']
programs = {p['kind']: p for p in review['programs']}
if (len(review['programs']) != 2 or set(programs) != {'packagedBackend', 'nativeView'}
        or programs['packagedBackend']['path'] != manifest['backend']['launch']['path']
        or programs['nativeView']['library'] != view['library']
        or programs['nativeView']['sha256'] != view['sha256']
        or sorted(review['permissions']) != ['backend.launch', 'browser.open', 'credentials.store', 'editor.open', 'network.request', 'ui.contribute', 'views.refresh', 'window.messages', 'window.progress', 'workspace.metadata']):
    raise ValueError(review)
print('Core: install review verified both programs, native digest and permissions')
del capabilities['nativeUI']
if validate()['error']['code'] != 'plugin.api.unsupported':
    raise ValueError('Host without nativeUI accepted the library')
print('Core: manifest accepted; missing nativeUI rejected')
