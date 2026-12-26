"""Generate a Windows AMD64 COFF resource for version 2.4.7 (stdlib only)."""
import struct
from pathlib import Path

def u(s):
    return (s+'\0').encode('utf-16le')
def align(b):
    return b+b'\0'*((-len(b))%4)
def block(key, val=b'', typ=0, children=()):
    b=align(b'\0'*6+u(key))+val
    for child in children:
        b=align(b)+child
    return struct.pack('<HHH',len(b),len(val)//2 if typ else len(val),typ)+b[6:]
strings={'FileDescription':'Solar System LCD','FileVersion':'2.4.7','InternalName':'SolarSystemLCD','OriginalFilename':'SolarSystemLCD.exe','ProductName':'Solar System LCD','ProductVersion':'2.4.7'}
fixed=struct.pack('<13I',0xFEEF04BD,0x10000,0x20004,7,0x20004,7,0x3f,0,0x40004,1,0,0,0)
blob=block('VS_VERSION_INFO',fixed,children=[block('StringFileInfo',typ=1,children=[block('040904B0',typ=1,children=[block(k,u(v),1) for k,v in strings.items()])]),block('VarFileInfo',typ=1,children=[block('Translation',struct.pack('<HH',0x409,1200))])])
def directory(id,target):
    return struct.pack('<IIHHHHII',0,0,0,0,0,1,id,target)
# Three directory levels (type, name, language), then data entry.
resource=directory(16,0x80000018)+directory(1,0x80000030)+directory(0x409,72)+struct.pack('<IIII',88,len(blob),1200,0)+blob
resource=align(resource)
# COFF header, .rsrc section, relocation against the section symbol.
raw=60; reloc=raw+len(resource); sym=reloc+10
header=struct.pack('<HHIIIHH',0x8664,1,0,sym,1,0,0)
section=struct.pack('<8sIIIIIIHHI',b'.rsrc',0,0,len(resource),raw,reloc,0,1,0,0x40300040)
relocation=struct.pack('<IIH',72,0,3)
symbol=struct.pack('<8sIhHBB',b'.rsrc',0,1,0,3,0)
Path(__file__).with_name('version_windows_amd64.syso').write_bytes(header+section+resource+relocation+symbol+struct.pack('<I',4))
