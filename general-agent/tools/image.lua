tools = {
    {
        name = "ReadImage",
        description = string.format(
            "Read an image file"
        ),
        parameters = {
            type = "object",
            properties = {
                path = {
                    type = "string",
                    description = "The path of the image file"
                }
            }
        },
        pre_msg = function(args)
            local path = args.path or ""
            return string.format("Reading image from %s", path)
        end,
        exec = function(args)
            local path = args.path or ""
            return {text="Image read successfully", image_path=path}, string.format("successfully read image from %s", path), nil
        end,
    },
}