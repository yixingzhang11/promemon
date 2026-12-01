import sys
import json

def main():
    if len(sys.argv) < 2:
        print("Provide config index")
        exit()
    index = int(sys.argv[1])

    data = None
    with open("../configs.json", 'r') as f:
        data = json.load(f)
    
    config = data[index]
    dirname = f'{config["model"]}-{config["protocol"]}-{config["dataset"]}'
    print(dirname)
    with open("../pipconfig.json", 'w') as f:
        json.dump(config, f)
    
    
if __name__ == '__main__':
    main()