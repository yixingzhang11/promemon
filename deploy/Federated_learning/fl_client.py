import sys, flwr as fl, torch, torch.nn as nn
from collections import OrderedDict
from torch.utils.data import DataLoader, Subset
from torchvision import datasets, transforms

cid, num, server = int(sys.argv[1]), int(sys.argv[2]), sys.argv[3]

# MLP with 0.1M
net = nn.Sequential(nn.Flatten(), nn.Linear(784, 128), nn.ReLU(), nn.Linear(128, 10))

# MLP with 0.2M
# net = nn.Sequential(
#     nn.Flatten(),
#     nn.Linear(784, 256),
#     nn.ReLU(),
#     nn.Linear(256, 128),
#     nn.ReLU(),
#     nn.Linear(128, 10)
# )

#CNN with 0.4M
# class SimpleCNN(nn.Module):
#     def __init__(self):
#         super().__init__()
#         self.net = nn.Sequential(
#             nn.Conv2d(1, 32, 3, padding=1),
#             nn.ReLU(),
#             nn.MaxPool2d(2),

#             nn.Conv2d(32, 64, 3, padding=1),
#             nn.ReLU(),
#             nn.MaxPool2d(2),

#             nn.Flatten(),
#             nn.Linear(64 * 7 * 7, 128),
#             nn.ReLU(),
#             nn.Linear(128, 10)
#         )

#     def forward(self, x):
#         return self.net(x)

# net = SimpleCNN()

tf = transforms.ToTensor()
train = datasets.FashionMNIST("<PI_WORKDIR>/data", train=True, download=False, transform=tf)
test = datasets.FashionMNIST("<PI_WORKDIR>/data", train=False, download=False, transform=tf)
loader = DataLoader(Subset(train, range(cid, len(train), num)), batch_size=32, shuffle=True)
# loader = DataLoader(Subset(train, range(cid, 400, num)), batch_size=32, shuffle=True)
# testloader = DataLoader(test, batch_size=256)
testloader = DataLoader(Subset(test, range(500)), batch_size=256)

class Client(fl.client.NumPyClient):
    def get_parameters(self, config):
        return [v.numpy() for v in net.state_dict().values()]

    def set_parameters(self, params):
        net.load_state_dict(OrderedDict(
            (k, torch.tensor(v)) for k, v in zip(net.state_dict().keys(), params)))

    def fit(self, params, config):
        self.set_parameters(params)
        opt = torch.optim.SGD(net.parameters(), lr=0.01, momentum=0.9)
        for x, y in loader:
            opt.zero_grad()
            nn.functional.cross_entropy(net(x), y).backward()
            opt.step()
        return self.get_parameters(config), len(loader.dataset), {}

    def evaluate(self, params, config):
        self.set_parameters(params)
        loss, correct = 0.0, 0
        with torch.no_grad():
            for x, y in testloader:
                out = net(x)
                loss += nn.functional.cross_entropy(out, y, reduction="sum").item()
                correct += (out.argmax(1) == y).sum().item()
        n = len(testloader.dataset)
        return loss / n, n, {"accuracy": correct / n}

fl.client.start_client(server_address=server, client=Client().to_client())