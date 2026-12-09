https://github.com/immortalwrt/immortalwrt

https://github.com/kiddin9/Kwrt

## Usage

```sh
sudo bash -c "bash <(curl -s https://build-scripts.immortalwrt.org/init_build_environment.sh)"

git clone -b openwrt-25.12 --single-branch --filter=blob:none https://github.com/immortalwrt/immortalwrt

./builder/build.py list
./builder/build.py show example
./builder/build.py build example
./builder/build.py clean
```
