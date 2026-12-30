"""Check the default unsigned preview installer without executing Windows code."""
import hashlib
import lzma
import pathlib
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
for text in ['Настроить микрофон заново','micforce','D15','-background','Мастер запустил MorphWheels','MorphWheels.Updating.0.22.0','мастер закроет его и запустит снова','Эффект микрофона (нужны права администратора)','Автозапуск с Dota 2','Параметры запуска в Steam','Ярлык на рабочем столе','SetupProcessToPageMs']:
    assert text in header,text
for text in ['VB-CABLE','Использовать имеющийся','MorphAudioExtension.inf','MorphAudioCapture.cat','pnputil']:
    assert text.lower() not in header.lower(),text
for f in ['dist/MorphWheels.exe','dist/MorphWheelsClient.exe','dist/MorphSession.exe','dist/MorphAudioSend.exe','dist/MorphAudioCapture.dll','README.md','THIRD_PARTY_NOTICES.txt']:
    assert (root/f).read_bytes() in blocks,f
helper=(root/'dist/MorphSession.exe').read_bytes()
assert hashlib.sha256(helper).hexdigest().encode() in (root/'dist/MorphWheels.exe').read_bytes()
assert b'asInvoker' in helper
dll=root/'voice/session/MorphWheelsCheck.dll'
if dll.exists():
    assert helper.count(dll.read_bytes())==1
print('Checked NSIS CRC, components, seven exact payload files, no INF/CAT')
print(len(blob),hashlib.sha256(blob).hexdigest())
