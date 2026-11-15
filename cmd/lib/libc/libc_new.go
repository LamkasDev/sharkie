package libc

// libc_operatorNew allocates an object through the title's new or malloc.
func libc_operatorNew(size uintptr) uintptr {
	if userNew != nil {
		return callUserMalloc(userNew.New, size)
	}

	return libc_malloc(max(size, 1))
}

// libc_operatorNewNothrow allocates an object through the title's nothrow new or malloc.
func libc_operatorNewNothrow(size, nothrow uintptr) uintptr {
	if userNew != nil {
		return callUserMalloc(userNew.NewNothrow, size, nothrow)
	}

	return libc_malloc(max(size, 1))
}

// libc_operatorNewArray allocates an array through the title's new[] or malloc.
func libc_operatorNewArray(size uintptr) uintptr {
	if userNew != nil {
		return callUserMalloc(userNew.NewArray, size)
	}

	return libc_malloc(max(size, 1))
}

// libc_operatorNewArrayNothrow allocates an array through the title's nothrow new[] or malloc.
func libc_operatorNewArrayNothrow(size, nothrow uintptr) uintptr {
	if userNew != nil {
		return callUserMalloc(userNew.NewArrayNothrow, size, nothrow)
	}

	return libc_malloc(max(size, 1))
}

// libc_operatorDelete frees an object through the title's delete or free.
func libc_operatorDelete(ptr uintptr) uintptr {
	if userNew != nil {
		return callUserMalloc(userNew.Delete, ptr)
	}

	return freeIfSet(ptr)
}

// libc_operatorDeleteNothrow frees an object through the title's nothrow delete or free.
func libc_operatorDeleteNothrow(ptr, nothrow uintptr) uintptr {
	if userNew != nil {
		return callUserMalloc(userNew.DeleteNothrow, ptr, nothrow)
	}

	return freeIfSet(ptr)
}

// libc_operatorDeleteArray frees an array through the title's delete[] or free.
func libc_operatorDeleteArray(ptr uintptr) uintptr {
	if userNew != nil {
		return callUserMalloc(userNew.DeleteArray, ptr)
	}

	return freeIfSet(ptr)
}

// libc_operatorDeleteArrayNothrow frees an array through the title's nothrow delete[] or free.
func libc_operatorDeleteArrayNothrow(ptr, nothrow uintptr) uintptr {
	if userNew != nil {
		return callUserMalloc(userNew.DeleteArrayNothrow, ptr, nothrow)
	}

	return freeIfSet(ptr)
}

// libc_operatorDeleteSized frees an object through the title's delete, ignoring the size.
func libc_operatorDeleteSized(ptr, _ uintptr) uintptr {
	return libc_operatorDelete(ptr)
}

// libc_operatorDeleteArraySized frees an array through the title's delete[], ignoring the size.
func libc_operatorDeleteArraySized(ptr, _ uintptr) uintptr {
	return libc_operatorDeleteArray(ptr)
}

// freeIfSet frees a non-null pointer, matching libc's default delete.
func freeIfSet(ptr uintptr) uintptr {
	if ptr == 0 {
		return 0
	}

	return libc_free(ptr)
}
