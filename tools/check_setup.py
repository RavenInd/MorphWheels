"""Check the default unsigned preview installer without executing Windows code."""
import hashlib
import lzma
import pathlib
import struct
import sys
import zlib

root = pathlib.Path(__file__).resolve().parents[1]
setup = pathlib.Path(sys.argv[1])
blob = setup.read_bytes()
def word(offset):
    return int.from_bytes(blob[offset:offset+4], 'little')
assert blob[:2] == b'MZ' and zlib.crc32(blob[512:-4]) == word(len(blob)-4)
pos = blob.index(b'NullsoftInst')+20
header_len = word(pos-8)
blocks = []
while pos < len(blob)-4:
    length = word(pos)
    pos += 4
    data = blob[pos:pos+(length & 0x7fffffff)]
    pos += len(data)
    if length >> 31:
        assert data[0] == 0x5d
        decoder = lzma.LZMADecompressor(format=lzma.FORMAT_RAW,filters=[
            {'id':lzma.FILTER_LZMA1,'dict_size':int.from_bytes(data[1:5],'little')}])
        data = decoder.decompress(data[5:],max_length=32<<20)
    blocks.append(data)
assert pos == len(blob)-4 and len(blocks[0]) == header_len
header = blocks[0].decode('utf-16-le',errors='ignore')
for text in ['RC2','Настроить микрофон заново','Переподключение через Dota (Insert)','micforce','MorphWheels.exe,-101','0.22.0','-background','Мастер запустил MorphWheels','MorphWheels.Updating.0.22.0','мастер закроет его и запустит снова','Эффект микрофона (нужны права администратора)','Автозапуск с Dota 2','Параметры запуска в Steam','Ярлык на рабочем столе','SetupProcessToPageMs']:
    assert text in header,text
for text in ['D25','Alpha Preview','VB-CABLE','Использовать имеющийся','MorphAudioExtension.inf','MorphAudioCapture.cat','pnputil']:
    assert text.lower() not in header.lower(),text
for f in ['dist/MorphWheels.exe','dist/MorphWheelsClient.exe','dist/MorphSession.exe','dist/MorphAudioSend.exe','dist/MorphAudioCapture.dll','README.md','THIRD_PARTY_NOTICES.txt']:
    assert (root/f).read_bytes() in blocks,f
helper=(root/'dist/MorphSession.exe').read_bytes()
# Windows Explorer uses VS_FIXEDFILEINFO even if the visible label is newer.
for component, image in (("setup", blob), ("session", helper)):
    offset = image.find(struct.pack("<I", 0xFEEF04BD))
    assert offset >= 0 and struct.unpack_from("<4I", image, offset+8) == (22, 35, 22, 35), component
print("Checked Windows file and product versions 0.22.0.35")
assert hashlib.sha256(helper).hexdigest().encode() in (root/'dist/MorphWheels.exe').read_bytes()
assert b'asInvoker' in helper
dll=root/'voice/session/MorphWheelsCheck.dll'
if dll.exists():
    assert helper.count(dll.read_bytes())==1
print('Checked NSIS CRC, components, seven exact payload files, no INF/CAT')
print(len(blob),hashlib.sha256(blob).hexdigest())

# Prevent stale helper, launcher, client and setup resources after a rebrand.
ico = (root / 'brand/MorphWheels.ico').read_bytes()
assert ico == (root / 'voice/session/MorphWheels.ico').read_bytes()
sizes = [16, 20, 24, 32, 40, 48, 64, 96, 128, 256]
assert struct.unpack_from('<HHH', ico) == (0, 1, len(sizes))
resources = [blob, helper, (root/'dist/MorphWheels.exe').read_bytes(),
             (root/'dist/MorphWheelsClient.exe').read_bytes()]
for i, size in enumerate(sizes):
    w, h, n, offset = struct.unpack_from('<BB6xII', ico, 6 + 16*i)
    assert (w or 256) == (h or 256) == size
    frame = ico[offset:offset+n]
    assert frame == (root / f'brand/MorphWheels-{size}.png').read_bytes()
    assert all(frame in binary for binary in resources), size
for svg, source in [('icon', 'MorphWheels'), ('mark', 'MorphWheels-Mark')]:
    assert (root/f'web/{svg}.svg').read_bytes() == (root/f'brand/{source}.svg').read_bytes()
print('Checked ten icon sizes in four Windows executables and both web assets')
