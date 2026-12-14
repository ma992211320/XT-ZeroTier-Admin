import ctypes
import sys


class CXString(ctypes.Structure):
    _fields_ = [('data', ctypes.c_void_p), ('private_flags', ctypes.c_uint)]


library = ctypes.CDLL(sys.argv[1])
library.clang_getClangVersion.restype = CXString
library.clang_getCString.argtypes = [CXString]
library.clang_getCString.restype = ctypes.c_char_p
library.clang_disposeString.argtypes = [CXString]
value = library.clang_getClangVersion()
try:
    version = library.clang_getCString(value).decode('utf-8')
finally:
    library.clang_disposeString(value)
if '15.0.6' not in version:
    raise SystemExit('Unexpected libclang version: ' + version)
print('Loaded LLVM bindgen library:', version)
