import pytest

from mixsim_predictor import synthetic
from mixsim_predictor.model import Model


@pytest.fixture(scope="session")
def rows():
    return synthetic.load()


@pytest.fixture(scope="session")
def model(rows):
    return Model.train(rows)
