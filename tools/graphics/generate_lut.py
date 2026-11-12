# generate_lut.py
def generate_gcn_lut(bpp):
    # AMD GCN Thick Micro-tiling Bit Mappings (idx offset bits)
    if bpp == 32:
        bit_map = {'x0':0, 'y0':1, 'x1':2, 'z0':3, 'y1':4, 'z1':5, 'x2':6, 'y2':7}
    elif bpp == 64:
        bit_map = {'x0':0, 'y0':1, 'z0':2, 'x1':3, 'y1':4, 'z1':5, 'x2':6, 'y2':7}
    elif bpp == 128:
        bit_map = {'x0':0, 'z0':1, 'y0':2, 'x1':3, 'y1':4, 'z1':5, 'x2':6, 'y2':7}
    else:
        raise ValueError("Unsupported BPP")

    print(f"const uint lut_{bpp}bpp[][16] = {{")

    # 4 Slices for thick micro-tiles
    for z in range(4):
        print("    {")
        z0 = (z >> 0) & 1
        z1 = (z >> 1) & 1

        # 8x8 micro-tile block
        for y in range(8):
            words = []
            # Each word packs 4 pixels (bytes in the shader)
            for chunk in range(2):
                word = 0
                for byte_ofs in range(4):
                    x = chunk * 4 + byte_ofs
                    x0 = (x >> 0) & 1
                    x1 = (x >> 1) & 1
                    x2 = (x >> 2) & 1
                    y0 = (y >> 0) & 1
                    y1 = (y >> 1) & 1
                    y2 = (y >> 2) & 1

                    idx = (x0 << bit_map['x0']) | \
                          (x1 << bit_map['x1']) | \
                          (x2 << bit_map['x2']) | \
                          (y0 << bit_map['y0']) | \
                          (y1 << bit_map['y1']) | \
                          (y2 << bit_map['y2']) | \
                          (z0 << bit_map['z0']) | \
                          (z1 << bit_map['z1'])

                    word |= (idx << (8 * byte_ofs))
                words.append(f"0x{word:08x}")
            print(f"        {words[0]}, {words[1]},")
        print("    },")
    print("};")

# Test it generates the original arrays correctly, then generate 128bpp
generate_gcn_lut(32)
# generate_gcn_lut(64)
# generate_gcn_lut(128)